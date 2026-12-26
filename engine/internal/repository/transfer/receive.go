package transfer

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/provenance"
	"example.org/bubbleengine/internal/repository/store"
)

func (p *TransferReport) checkSource(q ReceiveRequest, m bundleManifest) error {
	p.Trust = "unpinned"
	if q.From != "" && q.From != m.Source || q.SHA256 != "" && q.SHA256 != p.SHA256 {
		p.Trust = "mismatch"
		return fmt.Errorf("unexpected sender or bundle digest")
	}
	if q.From != "" && q.SHA256 != "" {
		p.Trust = "pinned"
	}
	if p.Trust != "pinned" && q.Confirm != "" {
		return fmt.Errorf("confirm only with a separately trusted --from and --sha256")
	}
	return nil
}

func (r source) workDigest() (string, error) {
	work, err := r.gather(origin{}, false)
	if err != nil {
		return "", err
	}
	return model.Digest(model.Encode(work)), nil
}

func DeliveryHistory(repo *store.Repo) ([]provenance.Delivery, error) {
	var history []provenance.Delivery
	err := repo.ReadConsistent(func(v store.Reading) error {
		if err := v.State.Ledger().CheckDeliveries(); err != nil {
			return err
		}
		history = v.State.Deliveries
		return nil
	})
	return history, err
}

func Receive(repo *store.Repo, q ReceiveRequest) (TransferReport, error) {
	p := TransferReport{Root: repo.State.Root, Preview: true, Trust: "unpinned"}
	var addition *store.Addition
	inspect := func(view store.Reading) error {
		r := source{view}
		b, base, err := readBaseline(q.Baseline)
		if err != nil {
			return err
		}
		var x bundle
		raw, err := readPacket(q.File, bundleKind, "", &x)
		if err != nil {
			return err
		}
		m := x.Manifest
		p.describe(m, raw)
		if err = p.checkSource(q, m); err != nil {
			return err
		}
		if m.Baseline != base || m.Receiver != b.Source || b.Source != r.State.History[0].Op {
			return fmt.Errorf("bundle was prepared for a different baseline or receiver")
		}
		for _, d := range r.State.Deliveries {
			if d.SHA256 == p.SHA256 {
				p.Duplicate = true
				p.Receipt = d.ID
				break
			}
		}
		for _, ref := range m.Requires {
			if !provenance.FullReference(ref) {
				return fmt.Errorf("invalid prerequisite ref")
			}
			file, err := r.ObjectPath(ref)
			if err != nil {
				return err
			}
			if info, err := os.Lstat(file); err != nil || !info.Mode().IsRegular() || !r.State.Released(ref) {
				p.Missing = append(p.Missing, ref)
			}
		}
		if len(p.Missing) > 0 {
			return fmt.Errorf("missing prerequisites %s", strings.Join(p.Missing, ", "))
		}
		if !p.Duplicate && (r.Base != b.Revision || b.Position != len(r.State.History) || b.Head != r.State.History[len(r.State.History)-1].Op) {
			return fmt.Errorf("receiver advanced beyond the baseline; issue a fresh baseline")
		}
		for _, ref := range b.Known {
			if !r.State.Released(ref) {
				return fmt.Errorf("unknown baseline release %s", ref)
			}
		}
		db, err := r.verifiedCatalog()
		if err != nil {
			return err
		}
		selected := provenance.Selection{Target: m.Target, History: m.History}
		db, p.Changes, err = selected.Verify(m.Difference, x.Objects, b.Known, db)
		if err != nil {
			return err
		}
		if err = m.checkTarget(db); err != nil {
			return err
		}
		p.Trace, err = r.State.Ledger().Compare(m.Source, m.History)
		if err != nil {
			return err
		}
		p.Consistent = true
		if p.Duplicate {
			if len(p.New)+len(p.NewOperations) > 0 {
				return fmt.Errorf("receipt references incomplete content")
			}
			p.Preview = q.Confirm == ""
			return nil
		}
		if p.Trust != "pinned" {
			return nil
		}
		work, err := r.workDigest()
		if err != nil {
			return err
		}
		p.Confirm = model.Digest(model.Encode([]string{"receive", p.SHA256, base, r.Base, r.Authority, work}))
		if q.Confirm == "" {
			return nil
		}
		if p.Confirm != q.Confirm {
			return fmt.Errorf("confirmation, bundle or local files changed; preview again")
		}
		if len(p.New)+len(p.NewOperations) == 0 {
			p.Duplicate = true
			p.Preview = false
			return nil
		}

		d := provenance.Delivery{Source: m.Source, Target: m.Target, Baseline: m.Baseline, SHA256: p.SHA256, Added: p.New, Forks: p.Forks}
		if n := len(p.NewOperations); n > 0 {
			d.History = slices.Clone(m.History[len(m.History)-n:])
		}
		addition = &store.Addition{Catalog: db, Receipt: d, Recheck: func() error {
			if err := unchanged(q.Baseline, m.Baseline); err != nil {
				return err
			}
			if err := unchanged(q.File, p.SHA256); err != nil {
				return err
			}
			now, err := r.workDigest()
			if err != nil {
				return err
			}
			if now != work {
				return fmt.Errorf("work files changed during receive")
			}
			return nil
		}}
		return nil
	}
	if q.Confirm == "" {
		err := repo.ReadConsistent(inspect)
		return p, err
	}
	id, err := repo.CommitDelivery(func(view store.Reading) (*store.Addition, error) {
		err := inspect(view)
		return addition, err
	})
	if id != "" {
		p.Preview = false
		p.Committed = true
		p.Receipt = id
	}
	return p, err
}
