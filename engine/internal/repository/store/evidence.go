package store

import (
	"fmt"
	"os"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/tree"
)

// This replaceable local index is not part of a snapshot or the publication
// ledger. A missing, malformed or torn index has no positive evidence.
type evidence struct {
	Ticket string            `json:"ticket"`
	Items  map[string][]byte `json:"items"`
}
type sealedEvidence struct {
	Book evidence `json:"book"`
	Sum  string   `json:"sha256"`
}

func decodeEvidence(raw []byte) (sealedEvidence, bool) {
	var e sealedEvidence
	ok := model.Decode(raw, &e) == nil && e.Book.Items != nil && model.Digest(model.Encode(e.Book)) == e.Sum
	return e, ok
}

// HistoricalEvidence retains the old environment and results for inspection.
// A reservation is transient and can never be checkpointed as a completed run.
func HistoricalEvidence(raw []byte) ([]byte, error) {
	e, ok := decodeEvidence(raw)
	if !ok {
		return nil, fmt.Errorf("invalid evidence index; revalidate locally first")
	}
	if e.Book.Ticket != "" {
		return nil, fmt.Errorf("unfinished verification; wait for the writer or rerun be test --force on trusted code")
	}
	return model.Encode(e), nil
}

func (r *Repo) evidence() (evidence, error) {
	file, err := tree.CheckedPath(r.meta(""), "evidence.json")
	if err != nil {
		return evidence{}, err
	}
	raw, err := os.ReadFile(file)
	if err != nil && !os.IsNotExist(err) {
		return evidence{}, err
	}
	e, ok := decodeEvidence(raw)
	if err != nil || !ok {
		return evidence{Items: map[string][]byte{}}, nil
	}
	return e.Book, nil
}

func (r *Repo) writeEvidence(e evidence) error {
	file, err := tree.CheckedPath(r.meta(""), "evidence.json")
	if err != nil {
		return err
	}
	return atomicWrite(file, model.Encode(sealedEvidence{e, model.Digest(model.Encode(e))}))
}

// Reserve retires superseded evidence BEFORE launching any process. An
// interrupted, cancelled or failed attempt never needs a compensating write.
// The brief writer lock protects the ticket, not the subsequent go commands.
func (r *Repo) Reserve(decide func(map[string][]byte) []string) error {
	r.ticket, r.proofBase = "", ""
	r.Proofs = nil
	if r.Base == "" {
		decide(nil)
		return nil
	}
	return r.exclusive(func() error {
		if err := r.checkBase(); err != nil {
			return err
		}
		e, err := r.evidence()
		if err != nil {
			return err
		}
		retire := decide(e.Items)
		if len(retire) == 0 && e.Ticket == "" {
			// A pure hit needs no durable reservation. Remember exactly
			// which evidence the final writer must see before accepting.
			r.proofBase = model.Digest(model.Encode(e))
			return nil
		}
		for _, key := range retire {
			delete(e.Items, key)
		}
		e.Ticket, err = operationID()
		if err != nil {
			return err
		}
		if err := r.writeEvidence(e); err != nil {
			return err
		}
		r.ticket = e.Ticket
		return nil
	})
}

// Called only with the writer lock held. A newer refusal must win even
// though it does not advance the project root.
func (r *Repo) finalCheck(target State) error {
	// The state checksum alone cannot detect a damaged object while its
	// ref is unchanged. Re-read just the loaded and newly staged closure.
	for _, ref := range model.Keys(r.DB) {
		if target.Published[ref] == "" {
			continue
		}
		file, err := r.object(ref)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(file)
		if err != nil || model.Digest(raw) != model.Digest(model.Encode(r.DB[ref])) || model.Reference(r.DB[ref]) != ref {
			return fmt.Errorf("fixed input %s changed during verification", ref)
		}
	}
	if err := r.recheckIdentity(); err != nil {
		return err
	}
	if r.ticket != "" || r.proofBase != "" {
		e, err := r.evidence()
		if err != nil {
			return err
		}
		if e.Ticket != r.ticket || r.proofBase != "" && model.Digest(model.Encode(e)) != r.proofBase {
			return fmt.Errorf("verification superseded by a later request or missing evidence")
		}
	}
	if r.Guard != nil {
		if err := r.Guard(); err != nil {
			return fmt.Errorf("final check: %w", err)
		}
	}
	return nil
}

func (r *Repo) saveProofs() error {
	if r.Proofs == nil || r.proofBase != "" {
		return nil
	}
	e, err := r.evidence()
	if err != nil {
		return err
	}
	if r.ticket != "" && e.Ticket != r.ticket {
		return fmt.Errorf("superseded verification")
	}
	for key, value := range r.Proofs {
		e.Items[key] = value
	}
	e.Ticket = ""
	return r.writeEvidence(e)
}

// Complete is the terminal step for a read-only verification. A mutation
// calls the same finalCheck inside Apply and saves only after all writes.
func (r *Repo) Complete() error {
	return r.exclusive(func() error {
		if err := r.checkBase(); err != nil {
			return err
		}
		if err := r.finalCheck(r.State); err != nil {
			return err
		}
		return r.saveProofs()
	})
}

// PeekEvidence is advisory. A real operation makes a new decision while
// reserving evidence under the writer lock, even after a preview.
func (r *Repo) PeekEvidence() (map[string][]byte, error) {
	e, err := r.evidence()
	return e.Items, err
}
