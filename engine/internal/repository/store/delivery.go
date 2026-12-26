package store

import (
	"fmt"
	"os"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/provenance"
)

// Ledger projects only the fields needed for public history checks.
func (s State) Ledger() provenance.Ledger {
	l := provenance.Ledger{Published: s.Published, Deliveries: s.Deliveries, History: make([]provenance.Operation, len(s.History))}
	for i, e := range s.History {
		op := provenance.Operation{Op: e.Op, Action: e.Action, Previous: e.Previous, Root: e.Root, Ref: e.Ref, Selections: e.Selections}
		if e.Details != nil {
			op.Publish, op.Target = e.Details.Publish, e.Details.Target
		}
		l.History[i] = op
	}
	return l
}

// Reading is valid for one callback while the writer lock is held. State is
// detached. Neither a writable Repo nor its object cache is handed out.
type Reading struct {
	Dir, Base, Authority string
	State                State
	repo                 *Repo
	sum                  string
}

func (v Reading) ObjectPath(ref string) (string, error) { return v.repo.object(ref) }

func (v Reading) Check(db model.Catalog) error {
	if err := v.repo.checkBase(); err != nil {
		return err
	}
	staged := *v.repo
	staged.DB = db
	return staged.finalCheck(staged.State)
}

func (r *Repo) checkOwner() error {
	if len(r.State.History) == 0 {
		return fmt.Errorf("initialize or open a project first")
	}
	if r.State.Pending != nil {
		return fmt.Errorf("finish be recover first")
	}
	if t := r.State.Team; t != nil {
		if r.Actor == "" || r.Actor != t.Owner {
			return fmt.Errorf("operation requires the current owner")
		}
		if err := r.recheckIdentity(); err != nil {
			return err
		}
	}
	return nil
}

// ReadConsistent holds the writer lock and exposes a read-only snapshot of
// committed repository metadata to the owner. The checkout is separate:
// callers repairing missing files must recheck inputs and create exclusively.
func (r *Repo) ReadConsistent(read func(Reading) error) error {
	return r.exclusive(func() error {
		if err := r.checkOwner(); err != nil {
			return err
		}
		v := Reading{Dir: r.Dir, Base: r.Base, Authority: r.Authority, repo: r}
		raw, err := readState(r)
		if err != nil {
			return err
		}
		if model.Digest(raw) != v.Base {
			return fmt.Errorf("stale project, reopen and recompute")
		}
		if err := unseal(raw, &v.State); err != nil {
			return err
		}
		v.sum = model.Digest(model.Encode(v.State))
		if model.Digest(model.Encode(r.State)) != v.sum {
			return fmt.Errorf("uncommitted changes to project metadata")
		}
		return read(v)
	})
}

// Addition contains no selectable root, file plan or authority change.
// Recheck covers the caller's mutable inputs immediately before commit.
type Addition struct {
	Catalog model.Catalog
	Receipt provenance.Delivery
	Recheck func() error
}

// CommitDelivery prepares against the locked state. A nil addition is a
// replay. A nonempty ID means the receipt is visible, even on a late error.
func (r *Repo) CommitDelivery(prepare func(Reading) (*Addition, error)) (string, error) {
	var visible string
	err := r.ReadConsistent(func(v Reading) error {
		a, err := prepare(v)
		if err != nil || a == nil {
			return err
		}
		if a.Recheck == nil {
			return fmt.Errorf("missing final input check")
		}
		id, err := operationID()
		if err != nil {
			return err
		}
		updated, err := r.State.Ledger().Append(id, a.Receipt, a.Catalog)
		if err != nil {
			return err
		}
		next := r.State
		next.Published, next.Deliveries = updated.Published, updated.Deliveries
		if len(model.Encode(next)) > provenance.MaxContents {
			return fmt.Errorf("delivery ledger exceeds budget")
		}
		// Immutable data alone is invisible. Only record below advances the index.
		staged := *r
		staged.DB = a.Catalog
		for _, ref := range a.Receipt.Added {
			if err := r.putObject(ref, a.Catalog[ref]); err != nil {
				return err
			}
		}
		if err = syncDirectory(r.meta("objects")); err != nil {
			return err
		}
		if err = r.step("prepared"); err != nil {
			return err
		}
		if err = staged.finalCheck(next); err != nil {
			return err
		}
		if err = a.Recheck(); err != nil {
			return err
		}
		if err = r.checkOwner(); err != nil {
			return err
		}
		if err = r.checkBase(); err != nil {
			return err
		}
		if model.Digest(model.Encode(r.State)) != v.sum {
			return fmt.Errorf("project metadata changed during delivery")
		}
		if err = r.record(next); err != nil {
			return err
		}
		visible = id
		if err = syncDirectory(r.meta("")); err != nil {
			return fmt.Errorf("receipt %s visible, check durability and redeliver: %w", id, err)
		}
		if err = r.step("visible"); err != nil {
			return fmt.Errorf("receipt %s already visible, repeat delivery to check: %w", id, err)
		}
		return nil
	})
	return visible, err
}

// InitCopy installs an already checked history in a fresh staging directory.
// Never replace an existing database, even an interrupted initialization.
func (r *Repo) InitCopy(s State, db model.Catalog) error {
	if s.Format != model.FormatVersion || s.Pending != nil {
		return fmt.Errorf("invalid or pending state")
	}
	if err := s.Ledger().Check(s.Root, db); err != nil {
		return err
	}
	if err := os.Mkdir(r.meta(""), 0700); err != nil {
		return err
	}
	return r.exclusive(func() error {
		if err := os.Mkdir(r.meta("objects"), 0700); err != nil {
			return err
		}
		for _, ref := range model.Keys(db) {
			if err := r.putObject(ref, db[ref]); err != nil {
				return err
			}
		}
		return r.record(s)
	})
}
