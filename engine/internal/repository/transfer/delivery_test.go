package transfer

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/store"
)

func TestTransfersRequireAnInitializedRepository(t *testing.T) {
	r := store.NewRepo(t.TempDir())
	if _, err := DeliveryHistory(r); err == nil {
		t.Fatal("uninitialized delivery history")
	}
	_, q := exchangeReceiver(t, exchangeSender(t))
	if _, err := Receive(r, q); err == nil {
		t.Fatal("uninitialized receive")
	}
}

func TestDeliveryProcessDeath(t *testing.T) {
	const phaseKey = "BUBBLE_TEST_DELIVERY_CHILD"
	const argsKey = "BUBBLE_TEST_DELIVERY_PATH"
	type retry struct {
		Directory string
		Request   ReceiveRequest
	}
	if phase := os.Getenv(phaseKey); phase != "" {
		var input retry
		if err := model.Decode(transferRead(t, os.Getenv(argsKey)), &input); err != nil {
			t.Fatal(err)
		}
		repo, err := store.OpenRepo(input.Directory)
		if err != nil {
			t.Fatal(err)
		}
		repo.Observe = func(stage string) error {
			if phase == stage {
				os.Exit(37)
			}
			return nil
		}
		_, err = Receive(repo, input.Request)
		t.Fatal("missed controlled exit", err)
	}
	sender := exchangeSender(t)
	introduced := sender.State.History[1].Ref
	for _, phase := range []string{"prepared", "visible"} {
		t.Run(phase, func(t *testing.T) {
			b, request := exchangeReceiver(t, sender)
			q, _ := previewDelivery(t, b, request)
			name := filepath.Join(t.TempDir(), "delivery.json")
			transferWrite(t, name, model.Encode(retry{b.Dir, q}))
			child := exec.Command(os.Args[0], "-test.run=^TestDeliveryProcessDeath$")
			child.Env = append(os.Environ(), phaseKey+"="+phase, argsKey+"="+name)
			output, err := child.CombinedOutput()
			var code *exec.ExitError
			if !errors.As(err, &code) || code.ExitCode() != 37 {
				t.Fatalf("child %v: %s", err, output)
			}
			for i := 0; i < 2; i++ {
				if _, err := store.Recover(b.Dir); err != nil {
					t.Fatal(err)
				}
			}
			live, err := store.OpenRepo(b.Dir)
			if err != nil {
				t.Fatal(err)
			}
			if live.State.Released(introduced) != (phase == "visible") || live.State.Root != b.State.Root || len(live.State.History) != 1 {
				t.Fatal("receipt visibility after process death")
			}
			got, err := Receive(live, q)
			if err != nil || got.Duplicate != (phase == "visible") || len(live.State.Deliveries) != 1 || !live.State.Released(introduced) {
				t.Fatal("unsafe retry", err)
			}
			if _, err = live.Load(introduced); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDeliveryRejectsRacingWriterOrChangedPackage(t *testing.T) {
	b, q := exchangeReceiver(t, exchangeSender(t))
	q, _ = previewDelivery(t, b, q)
	second, err := store.OpenRepo(b.Dir)
	if err != nil {
		t.Fatal(err)
	}
	original := transferRead(t, metadata(b, "state.json"))
	b.Observe = func(stage string) error {
		if stage != "prepared" {
			return nil
		}
		if _, err := Receive(second, q); err == nil || !strings.Contains(err.Error(), "busy") {
			t.Fatal("second writer entered", err)
		}
		transferWrite(t, q.File, []byte("changed during confirmation"))
		return nil
	}
	if _, err = Receive(b, q); err == nil || !strings.Contains(err.Error(), "changed") {
		t.Fatal(err)
	}
	if !bytes.Equal(original, transferRead(t, metadata(b, "state.json"))) {
		t.Fatal("changed after race")
	}
}

func TestConflictIsNotAnotherFork(t *testing.T) {
	a := exchangeSender(t)
	b, q := exchangeReceiver(t, a)
	q, _ = previewDelivery(t, b, q)
	if _, err := Receive(b, q); err != nil {
		t.Fatal(err)
	}
	// New baseline, same source operation number, different public action.
	next, _ := exchangeBundle(t, a, exchangeBase(t, b, Access{All: true}), 2, 2)
	var x bundle
	if _, err := readPacket(next.File, bundleKind, next.SHA256, &x); err != nil {
		t.Fatal(err)
	}
	op := x.Manifest.History[0].Op
	x.Manifest.History[0].Action = "publish-check"
	altered := pack(bundleKind, x)
	next.SHA256 = model.Digest(altered)
	transferWrite(t, next.File, altered)
	before := transferRead(t, metadata(b, "state.json"))
	p, err := Receive(b, next)
	if err == nil || !slices.Equal(p.Conflicts, []string{op}) || len(p.Forks) != 0 || !bytes.Equal(before, transferRead(t, metadata(b, "state.json"))) {
		t.Fatal("accepted conflicting source event", err, p.Conflicts)
	}
}

func TestDeliveryLimitsAndNarrowBaseline(t *testing.T) {
	a, b := proofRepo(t), proofRepo(t)
	root := a.State.Root
	have := exchangeBase(t, b, Access{Refs: []string{root}})
	p, err := Bundle(a, BundleRequest{Baseline: have, Target: root, Generator: "test", Allow: Access{Refs: model.Keys(a.State.Published)}})
	if err != nil || !slices.Equal(p.Reused, []string{root}) || len(p.New) != len(a.State.Published)-1 {
		t.Fatal("disclosed a wider baseline", err)
	}
	empty := exchangeBase(t, b, Access{Empty: true})
	q, p := exchangeBundle(t, a, empty, 0, 0)
	if len(p.Manifest.History) != 0 || len(p.Manifest.Requires) != 0 || len(p.Manifest.Objects) != len(a.State.Published) {
		t.Fatal("unexpected history or closure")
	}
	q, p = previewDelivery(t, b, q)
	if len(p.New) != 0 || len(p.Reused) != len(a.State.Published) {
		t.Fatal("did not recheck existing releases")
	}
	p, err = Receive(b, q)
	if err != nil || !p.Duplicate || len(b.State.Deliveries) != 0 {
		t.Fatal("created an empty operation", err)
	}
	oversized := filepath.Join(t.TempDir(), "oversized")
	transferWrite(t, oversized, nil)
	if err = os.Truncate(oversized, maxPacket+1); err != nil {
		t.Fatal(err)
	}
	q.File = oversized
	if _, err = Receive(b, q); err == nil || !strings.Contains(err.Error(), "budget") {
		t.Fatal("accepted oversized input", err)
	}
}
