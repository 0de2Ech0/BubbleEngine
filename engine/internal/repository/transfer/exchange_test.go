package transfer

import (
	"bytes"
	"errors"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/store"
)

func exchangeBase(t *testing.T, r *store.Repo, scope Access) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "base")
	report, err := Baseline(r, name, "test", scope)
	if err != nil {
		t.Fatal(err)
	}
	if report.SHA256 != model.Digest(transferRead(t, name)) {
		t.Fatal("baseline digest")
	}
	return name
}
func exchangeBundle(t *testing.T, sender *store.Repo, base string, start, end int) (ReceiveRequest, TransferReport) {
	t.Helper()
	q := BundleRequest{Baseline: base, Allow: Access{All: true}, Target: sender.State.Root, First: start, Last: end, Generator: "test"}
	p, err := Bundle(sender, q)
	if err != nil {
		t.Fatal(err)
	}
	if p.Confirm == "" || !p.Preview {
		t.Fatal("no preview digest")
	}
	q.Out = filepath.Join(t.TempDir(), "bundle")
	q.Confirm = p.Confirm
	w, err := Bundle(sender, q)
	if err != nil {
		t.Fatal(err)
	}
	data := transferRead(t, q.Out)
	if w.Preview || model.Digest(data) != p.SHA256 || int64(len(data)) != p.Bytes {
		t.Fatal("wrote unconfirmed content")
	}
	return ReceiveRequest{Baseline: base, File: q.Out, From: sender.State.History[0].Op, SHA256: p.SHA256}, p
}
func previewDelivery(t *testing.T, r *store.Repo, req ReceiveRequest) (ReceiveRequest, TransferReport) {
	t.Helper()
	before := transferRead(t, metadata(r, "state.json"))
	p, err := Receive(r, req)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Preview || p.Confirm == "" || !p.Consistent || p.Trust != "pinned" || !bytes.Equal(before, transferRead(t, metadata(r, "state.json"))) {
		t.Fatal("invalid preview", p)
	}
	req.Confirm = p.Confirm
	return req, p
}
func exchangeSender(t *testing.T) *store.Repo {
	t.Helper()
	a := proofRepo(t)
	publishUnused(t, a, "north", "north v2")
	return a
}

// Only the sender is read-only across cases. Give each receiver its own
// repository, baseline and bundle so interruption and retry stay isolated.
func exchangeReceiver(t *testing.T, sender *store.Repo) (*store.Repo, ReceiveRequest) {
	t.Helper()
	b := proofRepo(t)
	req, _ := exchangeBundle(t, sender, exchangeBase(t, b, Access{All: true}), 1, 2)
	return b, req
}

func TestReceiptDoesNotAdoptOrForgeLocalBatch(t *testing.T) {
	a, b := proofRepo(t), proofRepo(t)
	first := publishUnused(t, a, "north", "north v2")
	second := publishUnused(t, a, "rate", "rate v2")
	transferWrite(t, filepath.Join(a.Dir, "do-not-send"), []byte("private draft"))
	orig := model.Encode(b.State)
	files := transferRead(t, filepath.Join(b.Dir, "north/fee.go"))
	base := exchangeBase(t, b, Access{All: true})
	req, p := exchangeBundle(t, a, base, 1, 3)
	if len(p.Manifest.Objects) != 2 || len(p.Manifest.Requires) != len(b.State.Published) || bytes.Contains(transferRead(t, req.File), []byte("do-not-send")) {
		t.Fatal("wrong delta")
	}
	if !slices.Equal(p.Roots, []string{a.State.Root}) {
		t.Fatal("offered a child release as a project root", p.Roots)
	}
	untrusted, err := Receive(b, ReceiveRequest{Baseline: base, File: req.File})
	if err != nil || !untrusted.Consistent || untrusted.Trust != "unpinned" || untrusted.Confirm != "" {
		t.Fatal("implicit trust", err)
	}
	forged := req
	forged.From = b.State.History[0].Op
	if _, err = Receive(b, forged); err == nil {
		t.Fatal("wrong sender")
	}
	req, seen := previewDelivery(t, b, req)
	if len(seen.New) != 2 || len(seen.NewOperations) != 3 || !slices.Contains(seen.New, second) {
		t.Fatal(seen)
	}
	if !bytes.Equal(orig, model.Encode(b.State)) {
		t.Fatal("cancellation changed state")
	}
	local := b.State
	got, err := Receive(b, req)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Committed || got.Receipt == "" || len(b.State.Deliveries) != 1 || !b.State.Released(first) || !b.State.Released(second) {
		t.Fatal("lost import", got)
	}
	if b.State.Root != local.Root || !bytes.Equal(model.Encode(local.History), model.Encode(b.State.History)) || !bytes.Equal(files, transferRead(t, filepath.Join(b.Dir, "north/fee.go"))) || b.State.Team != local.Team {
		t.Fatal("import changed selection, history, permissions or files")
	}
	if b.State.SameBatch([]string{first, second}) {
		t.Fatal("transit grouped independent releases")
	}
	final := transferRead(t, metadata(b, "state.json"))
	again, err := Receive(b, req)
	if err != nil || !again.Duplicate || again.Receipt != got.Receipt || !bytes.Equal(final, transferRead(t, metadata(b, "state.json"))) {
		t.Fatal("duplicate changed state", err)
	}
	file := filepath.Join(t.TempDir(), "full.json")
	backup, err := Backup(b, file, "test")
	if err != nil {
		t.Fatal(err)
	}
	copy := filepath.Join(t.TempDir(), "back")
	if _, err = Restore(file, copy, backup.SHA256, "", ""); err != nil {
		t.Fatal(err)
	}
	restored, err := store.OpenRepo(copy)
	if err != nil || !bytes.Equal(model.Encode(restored.State), model.Encode(b.State)) {
		t.Fatal("lost provenance", err)
	}
}

func TestScopeAndOutOfOrderDelivery(t *testing.T) {
	a, b := proofRepo(t), proofRepo(t)
	added := publishUnused(t, a, "north", "private release")
	base := exchangeBase(t, b, Access{All: true})
	req := BundleRequest{Baseline: base, Target: a.State.Root, First: 1, Last: 2, Generator: "test", Allow: Access{Refs: []string{a.State.Root}}}
	report, err := Bundle(a, req)
	if err == nil || !slices.Contains(report.Unauthorized, added) || len(report.Unauthorized) < 2 {
		t.Fatal("authorization failed open", err, report.Unauthorized)
	}
	last, _ := exchangeBundle(t, a, base, 2, 2)
	gap, err := Receive(b, last)
	if err == nil || !slices.Contains(gap.MissingOperations, a.State.History[0].Op) {
		t.Fatal("lost missing predecessor", err)
	}
	first, _ := exchangeBundle(t, a, base, 1, 1)
	approved, _ := previewDelivery(t, b, first)
	if _, err = Receive(b, approved); err != nil {
		t.Fatal(err)
	}
	if _, err = Receive(b, last); err == nil || !strings.Contains(err.Error(), "baseline") {
		t.Fatal("accepted stale baseline", err)
	}
	last, _ = exchangeBundle(t, a, exchangeBase(t, b, Access{All: true}), 2, 2)
	approved, report = previewDelivery(t, b, last)
	if len(report.NewOperations) != 1 || report.NewOperations[0] != a.State.History[1].Op {
		t.Fatal(report)
	}
	if _, err = Receive(b, approved); err != nil || !b.State.Released(added) {
		t.Fatal("could not continue", err)
	}
}

func TestExchangeRefusesChangedInputsAndRecoversInterruptedWrite(t *testing.T) {
	interruption := errors.New("test writer interrupted")
	sender := exchangeSender(t)
	introduced := sender.State.History[1].Ref
	for _, tc := range []struct{ stage, want string }{
		{"base", "receiver advanced beyond the baseline"},
		{"work", "confirmation, bundle or local files changed"},
		{"package", "invalid " + bundleKind + " container"},
		{"lock", "writer busy"},
		{"prepared", ""},
		{"visible", ""},
	} {
		t.Run(tc.stage, func(t *testing.T) {
			stage := tc.stage
			b, req := exchangeReceiver(t, sender)
			req, _ = previewDelivery(t, b, req)
			if stage == "base" {
				publishUnused(t, b, "north", "advance")
			}
			if stage == "package" {
				raw := transferRead(t, req.File)
				transferWrite(t, req.File, raw[:len(raw)-1])
			}
			if stage == "work" {
				transferWrite(t, filepath.Join(b.Dir, "local"), []byte("draft"))
			}
			before := transferRead(t, metadata(b, "state.json"))
			b.Observe = func(point string) error {
				if point == stage {
					return interruption
				}
				return nil
			}
			release := func() {}
			if stage == "lock" {
				var err error
				release, err = store.LockWriter(metadata(b, "writer"))
				if err != nil {
					t.Fatal(err)
				}
			}
			got, err := Receive(b, req)
			release()
			if stage == "prepared" || stage == "visible" {
				if !errors.Is(err, interruption) {
					t.Fatal("stopped at wrong step", err)
				}
				if _, err = store.Recover(b.Dir); err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("receive: got %v, want %q", err, tc.want)
			}
			live, err := store.OpenRepo(b.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if stage == "visible" {
				if !got.Committed || !live.State.Released(introduced) || len(live.State.Deliveries) != 1 {
					t.Fatal("lost committed batch")
				}
			} else if got.Committed || !bytes.Equal(before, transferRead(t, metadata(b, "state.json"))) || live.State.Released(introduced) {
				t.Fatal("partial visibility")
			}
			if stage == "prepared" || stage == "visible" {
				retried, err := Receive(live, req)
				if err != nil || retried.Duplicate != (stage == "visible") || len(live.State.Deliveries) != 1 || !live.State.Released(introduced) {
					t.Fatal("retry failed", err)
				}
			}
		})
	}
}
func TestExchangeRefusesForgedOrIncompletePackages(t *testing.T) {
	a := exchangeSender(t)
	b, req := exchangeReceiver(t, a)
	key := a.State.History[1].Ref
	before := transferRead(t, metadata(b, "state.json"))
	extra := a.DB[key]
	extra.Doc = "unrelated"
	for _, tc := range []struct {
		name, want string
		edit       func(*bundle)
	}{
		{"missing", "missing or extra transfer objects", func(x *bundle) { delete(x.Objects, key) }},
		{"extra", "missing or extra transfer objects", func(x *bundle) { x.Objects.Put(extra) }},
		{"wrong digest", "corrupt or oversized object", func(x *bundle) {
			asset := x.Objects[key]
			asset.Doc = "substitution"
			x.Objects[key] = asset
		}},
		{"package depends on unknown", "missing prerequisites", func(x *bundle) { x.Manifest.Requires = append(x.Manifest.Requires, key) }},
		{"wrong baseline", "bundle was prepared for a different baseline", func(x *bundle) { x.Manifest.Baseline = strings.Repeat("a", 64) }},
		{"wrong order", "missing source predecessor", func(x *bundle) { slices.Reverse(x.Manifest.History) }},
		{"lost link", "noncontiguous source operations", func(x *bundle) { x.Manifest.History[1].After = strings.Repeat("0", 32) }},
		{"broken position", "unexpected root movement in publish", func(x *bundle) { x.Manifest.History[1].Previous = key }},
		{"duplicate receipt", "invalid predecessor", func(x *bundle) { x.Manifest.History[1].Op = x.Manifest.History[0].Op }},
		{"filesystem escape", "unsafe or overlong portable path", func(x *bundle) {
			o := x.Objects[key]
			o.Files = maps.Clone(o.Files)
			o.Files["../out"] = nil
			replaceObject(t, x, key, o)
		}},
		{"case collision", "ambiguous paths", func(x *bundle) {
			o := x.Objects[key]
			o.Files = maps.Clone(o.Files)
			o.Files["FEE.GO"] = nil
			replaceObject(t, x, key, o)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var x bundle
			if _, err := readPacket(req.File, bundleKind, req.SHA256, &x); err != nil {
				t.Fatal(err)
			}
			tc.edit(&x)
			altered := req
			altered.File = filepath.Join(t.TempDir(), "tampered")
			raw := pack(bundleKind, x)
			altered.SHA256 = model.Digest(raw)
			transferWrite(t, altered.File, raw)
			bad, err := Receive(b, altered)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("receive: got %v, want %q", err, tc.want)
			}
			if bad.Committed || !bytes.Equal(before, transferRead(t, metadata(b, "state.json"))) {
				t.Fatal("changed receiver on rejection", bad)
			}
			if (tc.name == "missing" || tc.name == "package depends on unknown") && !slices.Equal(bad.Missing, []string{key}) {
				t.Fatal("imprecise missing list", bad)
			}
			if tc.name == "extra" && !slices.Equal(bad.Extra, []string{model.Reference(extra)}) {
				t.Fatal("imprecise extra list", bad)
			}
			if tc.name == "wrong order" && !slices.Equal(bad.MissingOperations, []string{req.From}) {
				t.Fatal("imprecise missing predecessor", bad)
			}
		})
	}
}
func replaceObject(t *testing.T, x *bundle, old string, o model.Bubble) {
	t.Helper()
	delete(x.Objects, old)
	ref := x.Objects.Put(o)
	x.Manifest.History[1].Ref = ref
	x.Manifest.Objects[0].Ref = ref
}

func TestLocalOperationBetweenSiblingDeliveries(t *testing.T) {
	receiver := proofRepo(t)
	initial := receiver.State.Root
	common := filepath.Join(t.TempDir(), "common")
	saved, err := Backup(receiver, common, "test")
	if err != nil {
		t.Fatal(err)
	}
	sibling := func(note string) *store.Repo {
		dir := filepath.Join(t.TempDir(), "sibling")
		if _, err := Restore(common, dir, saved.SHA256, "", ""); err != nil {
			t.Fatal(err)
		}
		s, err := store.OpenRepo(dir)
		if err != nil {
			t.Fatal(err)
		}
		publishUnused(t, s, "north", note)
		return s
	}
	first, last := sibling("first"), sibling("last")
	q, _ := exchangeBundle(t, first, exchangeBase(t, receiver, Access{All: true}), 1, 2)
	q, _ = previewDelivery(t, receiver, q)
	if _, err := Receive(receiver, q); err != nil {
		t.Fatal(err)
	}
	publishUnused(t, receiver, "north", "local")
	q, _ = exchangeBundle(t, last, exchangeBase(t, receiver, Access{All: true}), 2, 2)
	q, preview := previewDelivery(t, receiver, q)
	if len(preview.Forks) != 2 {
		t.Fatalf("expected two siblings, got %+v", preview.Forks)
	}
	got, err := Receive(receiver, q)
	if err != nil || !got.Committed {
		t.Fatal("confirmation disagreed with preview", err)
	}
	if !slices.Equal(preview.Forks, got.Forks) || got.Forks[0].Existing != first.State.History[1].Op || got.Forks[1].Existing != receiver.State.History[1].Op {
		t.Fatal("forks must follow the order seen by the receiver", preview.Forks, got.Forks)
	}
	for _, branch := range got.Forks {
		if branch.Parent != receiver.State.History[0].Op || branch.Incoming != last.State.History[1].Op {
			t.Fatal("wrong shared parent or incoming publication", branch)
		}
	}
	if again, err := Receive(receiver, q); err != nil || !again.Duplicate || again.Receipt != got.Receipt {
		t.Fatal("failed replay", err)
	}
	history, err := DeliveryHistory(receiver)
	if err != nil || len(history) != 2 || !slices.Equal(history[1].Forks, got.Forks) || len(receiver.State.History) != 2 || receiver.State.Root != initial {
		t.Fatal("inconsistent local or source history", err, history)
	}
	if _, err := Backup(receiver, "", "test"); err != nil {
		t.Fatal("cannot back up interleaved deliveries", err)
	}
}

func TestBranchAndPureSelectionProvenance(t *testing.T) {
	a, b := proofRepo(t), proofRepo(t)
	ref := publishUnused(t, a, "north", "before branch")
	req, _ := exchangeBundle(t, a, exchangeBase(t, b, Access{All: true}), 1, 2)
	req, _ = previewDelivery(t, b, req)
	if _, err := Receive(b, req); err != nil {
		t.Fatal(err)
	}
	old := a.State.Root
	snapshot := filepath.Join(t.TempDir(), "common")
	backup, err := Backup(a, snapshot, "test")
	if err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "other")
	if _, err = Restore(snapshot, clone, backup.SHA256, "", ""); err != nil {
		t.Fatal(err)
	}
	other, err := store.OpenRepo(clone)
	if err != nil {
		t.Fatal(err)
	}
	next, err := a.DB.Select(old, "north", ref)
	if err != nil {
		t.Fatal(err)
	}
	before, err := emit.Render(a.DB, old)
	if err != nil {
		t.Fatal(err)
	}
	after, err := emit.Render(a.DB, next)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Commit("adopt", next, ref, before, after); err != nil {
		t.Fatal(err)
	}
	req, _ = exchangeBundle(t, a, exchangeBase(t, b, Access{All: true}), 3, 3)
	req, _ = previewDelivery(t, b, req)
	if _, err = Receive(b, req); err != nil {
		t.Fatal(err)
	}
	publishUnused(t, other, "north", "alternative")
	req, _ = exchangeBundle(t, other, exchangeBase(t, b, Access{All: true}), 3, 3)
	req, status := previewDelivery(t, b, req)
	if len(status.Forks) != 1 {
		t.Fatal("failed to report fork", status)
	}
	if _, err = Receive(b, req); err != nil {
		t.Fatal(err)
	}
	if err = a.Commit("adopt", old, old, after, before); err != nil {
		t.Fatal(err)
	}
	req, sent := exchangeBundle(t, a, exchangeBase(t, b, Access{All: true}), 4, 4)
	req, status = previewDelivery(t, b, req)
	if len(sent.Manifest.Objects) != 0 || len(status.New) != 0 || len(status.NewOperations) != 1 {
		t.Fatal("empty object delta lost the selection")
	}
	if _, err = Receive(b, req); err != nil {
		t.Fatal(err)
	}
	if len(b.State.History) != 1 || b.State.Root != old || len(b.State.Deliveries) != 4 {
		t.Fatal("grafted a remote chain")
	}
	if _, err = Backup(b, "", "test"); err != nil {
		t.Fatal(err)
	}
}
