package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/store"
	"example.org/bubbleengine/internal/repository/transfer"
)

func TestExchangeProjectsOnlyAnExplicitReviewedPublication(t *testing.T) {
	for _, publish := range []bool{false, true} {
		t.Run("publish="+strconv.FormatBool(publish), func(t *testing.T) {
			dir, admin, writer := managedProject(t)
			run := func(args ...string) any {
				t.Helper()
				out, err := Run(dir, args)
				if err != nil {
					t.Fatal(args, err)
				}
				return out
			}
			out := t.TempDir()
			work := filepath.Join(out, "workspace-only")
			t.Setenv("BE_IDENTITY", writer)
			draft := run("draft", "north", work).(result)["draft"].(string)
			file := filepath.Join(work, "fee.go")
			raw, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(file, append(raw, []byte("\n// reviewed release\n")...), 0600); err != nil {
				t.Fatal(err)
			}
			id := run("stage", draft).(result)["stage"].(string)
			t.Setenv("BE_IDENTITY", admin)
			args := []string{"review", id}
			if publish {
				args = append(args, "--publish")
			}
			reviewed := run(args...).(result)
			r, err := store.OpenRepo(dir)
			if err != nil {
				t.Fatal(err)
			}
			n := len(r.State.History)
			review := r.State.History[n-1]
			root := r.State.History[0].Root
			ref := review.Details.Target
			if ref == root || r.State.Root != root || r.State.Released(ref) != publish || (reviewed["published"] == ref) != publish {
				t.Fatal("expected independent review without selection")
			}
			recipient, _ := shopRepo(t)
			base, packet := filepath.Join(out, "base"), filepath.Join(out, "part")
			if _, err = transfer.Baseline(recipient, base, "test", transfer.Access{All: true}); err != nil {
				t.Fatal(err)
			}
			intent := []string{"bundle", base, "--target", root, "--history", "1:" + strconv.Itoa(n)}
			send := append(slices.Clone(intent), "--all")
			offer := run(send...).(transfer.TransferReport)
			event := offer.Manifest.History[n-1]
			if event.Op != review.Op || event.Root != root || slices.Contains(offer.New, ref) != publish {
				t.Fatalf("review publication lost or leaked: publish=%t, event=%+v, sent=%v", publish, event, offer.New)
			}
			if publish {
				if event.Action != "publish" || event.Ref != ref {
					t.Fatal("wrong public release", event)
				}
				if !slices.Contains(offer.Roots, ref) || !slices.Contains(offer.Roots, root) {
					t.Fatal("published root missing from choices", offer.Roots)
				}
				if _, err = Run(dir, append(intent, "--allow", root)); err == nil || !strings.Contains(err.Error(), ref) {
					t.Fatal("missing reviewed release outside the sharing scope", err)
				}
			} else if event.Action != "checkpoint" || event.Ref != root {
				t.Fatal("private review appeared on the wire")
			}
			run(append(send, "--out", packet, "--confirm", offer.Confirm)...)
			data, err := os.ReadFile(packet)
			if err != nil {
				t.Fatal(err)
			}
			for _, private := range []string{"alice", "carol", "workspace-only", draft, id, review.Details.Report, review.Details.Environment} {
				if private == "" || bytes.Contains(data, []byte(private)) {
					t.Fatal("disclosed private review material")
				}
			}
			req := transfer.ReceiveRequest{Baseline: base, File: packet, From: offer.Manifest.Source, SHA256: offer.SHA256}
			preview, err := transfer.Receive(recipient, req)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(preview.Roots, offer.Roots) || slices.Contains(preview.Roots, ref) != publish {
				t.Fatal("incorrect advertised root choices")
			}
			req.Confirm = preview.Confirm
			before := recipient.State.Root
			if got, err := transfer.Receive(recipient, req); err != nil || !got.Committed || recipient.State.Root != before || recipient.State.Released(ref) != publish {
				t.Fatal("wrong received release or selection", err)
			}
		})
	}
}

func TestTransferCommandsHonorTeamWithoutToolchain(t *testing.T) {
	dir, admin, writer := managedProject(t)
	sender, _ := shopRepo(t)
	t.Setenv("PATH", "")
	t.Setenv("GOROOT", "")
	d := t.TempDir()
	base, file := filepath.Join(d, "base"), filepath.Join(d, "bundle")
	for _, args := range [][]string{
		{"baseline", base}, {"baseline", base, "--empty", "--all"}, {"baseline", base, "--have", "not-a-ref"},
		{"bundle", base, "--target", sender.State.Root, "--all", "--history", "1:0"}, {"bundle", base, "--all", "--out", file},
		{"receive", base, file, "--confirm", "x"}, {"deliveries", "extra"},
	} {
		if _, err := Run(sender.Dir, args); err == nil {
			t.Fatal("invalid arguments", args)
		}
	}
	for _, args := range [][]string{{"baseline", base, "--all"}, {"receive", base, file}, {"bundle", base, "--target", sender.State.Root, "--all"}, {"deliveries"}} {
		t.Setenv("BE_IDENTITY", writer)
		if _, err := Run(dir, args); err == nil || !strings.Contains(err.Error(), "owner") {
			t.Fatal("team member could transfer", args, err)
		}
	}
	t.Setenv("BE_IDENTITY", admin)
	before, err := store.OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Run(dir, []string{"baseline", base, "--all"}); err != nil {
		t.Fatal(err)
	}
	send := []string{"bundle", base, "--target", sender.State.Root, "--all", "--history", "1:1"}
	value, err := Run(sender.Dir, send)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("preview wrote a file")
	}
	x := value.(transfer.TransferReport)
	if _, err = Run(sender.Dir, append(send, "--out", file, "--confirm", x.Confirm)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"alice", "carol", "identityDigest", "approval", "reviewer", "authority", "draftDir", "member"} {
		if bytes.Contains(data, []byte(secret)) {
			t.Fatal("leaked private metadata", secret)
		}
	}
	receive := []string{"receive", base, file, "--from", x.Manifest.Source, "--sha256", x.SHA256}
	value, err = Run(dir, receive)
	if err != nil {
		t.Fatal(err)
	}
	p := value.(transfer.TransferReport)
	if p.Confirm == "" || !strings.Contains(human("receive", reply{OK: true, Data: p}), p.Confirm) {
		t.Fatal("missing receiver confirmation")
	}
	if _, err = Run(dir, append(receive, "--confirm", p.Confirm)); err != nil {
		t.Fatal(err)
	}
	live, err := store.OpenRepo(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(model.Encode(before.State.Team), model.Encode(live.State.Team)) || !bytes.Equal(model.Encode(before.State.History), model.Encode(live.State.History)) || before.State.Root != live.State.Root || len(live.State.Deliveries) != 1 {
		t.Fatal("receive changed permissions, selection or history")
	}
	if _, err = Run(dir, []string{"adopt", ".=" + sender.State.Root}); err == nil || !strings.Contains(err.Error(), "managed") {
		t.Fatal("receive bypassed review", err)
	}
	if _, err = Run(dir, []string{"deliveries"}); err != nil {
		t.Fatal(err)
	}
	if _, err = Run(dir, []string{"backup", "--preview"}); err != nil {
		t.Fatal(err)
	}
}
