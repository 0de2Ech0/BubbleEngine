package transfer

import (
	"fmt"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
	"example.org/bubbleengine/internal/repository/provenance"
	"example.org/bubbleengine/internal/repository/store"
)

const baselineKind = "be/baseline"
const bundleKind = "be/bundle"

type Access = provenance.Access

type baseline struct {
	origin
	Revision string   `json:"revision"`
	Position int      `json:"position"`
	Head     string   `json:"head"`
	Known    []string `json:"known"`
}
type BaselineReport struct {
	Source   string   `json:"source"`
	SHA256   string   `json:"sha256"`
	Bytes    int64    `json:"bytes"`
	Known    []string `json:"known"`
	Position int      `json:"position"`
	Head     string   `json:"head"`
}

func readBaseline(file string) (baseline, string, error) {
	var b baseline
	raw, err := readPacket(file, baselineKind, "", &b)
	if err != nil {
		return b, "", err
	}
	if err = b.origin.check(); err != nil {
		return b, "", err
	}
	if len(b.Known) > provenance.MaxEntries || b.Position < 1 || b.Position > provenance.MaxEntries || !provenance.ValidHex(b.Head, 32) || !provenance.ValidHex(b.Revision, 64) {
		return b, "", fmt.Errorf("invalid baseline")
	}
	return b, model.Digest(raw), nil
}

func (r source) verifiedCatalog() (model.Catalog, error) {
	db, err := r.readCatalog(model.Keys(r.State.Published))
	if err != nil {
		return nil, err
	}
	if _, err = provenance.ValidateCatalog(db); err != nil {
		return nil, err
	}
	if err = r.State.Ledger().Check(r.State.Root, db); err != nil {
		return nil, err
	}
	return db, nil
}

func Baseline(repo *store.Repo, file, version string, scope Access) (BaselineReport, error) {
	var out BaselineReport
	err := repo.ReadConsistent(func(view store.Reading) error {
		r := source{view}
		known, err := scope.Resolve(r.State.Published, true)
		if err != nil {
			return err
		}
		db, err := r.verifiedCatalog()
		if err != nil {
			return err
		}
		n := len(r.State.History)
		b := baseline{identify(r.State, version), r.Base, n, r.State.History[n-1].Op, model.Keys(known)}
		if err = b.origin.check(); err != nil {
			return err
		}
		data := pack(baselineKind, b)
		if err = r.Check(db); err != nil {
			return err
		}
		if err = r.writePacket(file, data); err != nil {
			return err
		}
		out = BaselineReport{b.Source, model.Digest(data), int64(len(data)), b.Known, n, b.Head}
		return nil
	})
	return out, err
}

type BundleRequest struct {
	Baseline, Target, Generator string
	Allow                       Access
	First, Last                 int
	Out, Confirm                string
}
type ReceiveRequest struct {
	Baseline, File, From, SHA256, Confirm string
}
type bundleManifest struct {
	origin
	Receiver string                   `json:"receiver"`
	Baseline string                   `json:"baseline"`
	Target   string                   `json:"target"`
	History  []provenance.SourceEvent `json:"history"`
	provenance.Difference
}
type bundle struct {
	Manifest bundleManifest `json:"manifest"`
	Objects  model.Catalog  `json:"objects"`
}

type TransferReport struct {
	Root        string         `json:"root"`
	Manifest    bundleManifest `json:"manifest"`
	SHA256      string         `json:"sha256"`
	Bytes       int64          `json:"bytes"`
	Files       int            `json:"files"`
	ObjectBytes int64          `json:"objectBytes"`
	Trust       string         `json:"trust"`
	Consistent  bool           `json:"consistent"`
	Preview     bool           `json:"preview"`
	Confirm     string         `json:"confirm,omitempty"`
	Committed   bool           `json:"committed"`
	Duplicate   bool           `json:"duplicate"`
	Receipt     string         `json:"receipt,omitempty"`
	provenance.Changes
	provenance.Trace
	Roots        []string `json:"roots"`
	Unauthorized []string `json:"unauthorized,omitempty"`
}

func (p *TransferReport) describe(m bundleManifest, raw []byte) {
	p.Manifest = m
	p.Bytes = int64(len(raw))
	p.SHA256 = model.Digest(raw)
	for _, o := range m.Objects {
		p.Files += len(o.Files)
		p.ObjectBytes += o.Bytes
	}
	roots := map[string]bool{m.Target: true}
	for _, e := range m.History {
		roots[e.Root] = true
		if e.Previous != "" {
			roots[e.Previous] = true
		}
		// A whole-root release may have been published but never selected.
		if ref := e.Selections["."]; e.Action == "publish" && ref != "" {
			roots[ref] = true
		}
	}
	p.Roots = model.Keys(roots)
}

func (m bundleManifest) checkTarget(db model.Catalog) error {
	if err := m.origin.check(); err != nil {
		return err
	}
	if !provenance.FullReference(m.Target) || len(m.History) > provenance.MaxEntries || len(m.Objects)+len(m.Requires) > provenance.MaxEntries {
		return fmt.Errorf("invalid target or bundle limits")
	}
	if _, err := emit.RenderFor(db, m.Target, m.Platform); err != nil {
		return fmt.Errorf("target must be an exportable root: %w", err)
	}
	return nil
}

func (r source) makeBundle(q BundleRequest, b baseline, hash string, db model.Catalog, p *TransferReport) (bundle, error) {
	m := bundleManifest{origin: identify(r.State, q.Generator), Baseline: hash, Receiver: b.Source, Target: q.Target}
	var x bundle
	allowed, err := q.Allow.Resolve(r.State.Published, false)
	if err != nil {
		return x, err
	}
	if q.First != 0 || q.Last != 0 {
		if q.First < 1 || q.Last < q.First || q.Last > len(r.State.History) {
			return x, fmt.Errorf("expected an inclusive one-based history range")
		}
		projected, err := r.State.Ledger().Project()
		if err != nil {
			return x, err
		}
		m.History = projected[q.First-1 : q.Last]
		for _, e := range m.History {
			if err = e.Validate(m.Source); err != nil {
				return x, err
			}
		}
	}
	s := provenance.Selection{Target: m.Target, History: m.History}
	m.Difference, x.Objects, p.Missing, p.Unauthorized, err = s.Plan(db, b.Known, allowed)
	if err != nil {
		return x, err
	}
	if err = m.checkTarget(db); err != nil {
		return x, err
	}
	x.Manifest = m
	return x, nil
}

func Bundle(repo *store.Repo, q BundleRequest) (TransferReport, error) {
	p := TransferReport{Root: repo.State.Root, Trust: "local", Preview: true}
	err := repo.ReadConsistent(func(view store.Reading) error {
		r := source{view}
		if (q.Out == "") != (q.Confirm == "") {
			return fmt.Errorf("preview first, then provide --out and --confirm together")
		}
		b, base, err := readBaseline(q.Baseline)
		if err != nil {
			return err
		}
		db, err := r.verifiedCatalog()
		if err != nil {
			return err
		}
		x, err := r.makeBundle(q, b, base, db, &p)
		if err != nil {
			return err
		}
		raw := pack(bundleKind, x)
		if len(raw) > maxPacket {
			return fmt.Errorf("bundle exceeds transfer budget")
		}
		p.describe(x.Manifest, raw)
		p.New, p.Reused = model.Keys(x.Objects), x.Manifest.Requires
		p.Confirm = model.Digest(model.Encode([]string{"send", r.Base, r.Authority, p.SHA256}))
		p.Consistent = true
		if q.Out == "" {
			return nil
		}
		if p.Confirm != q.Confirm {
			return fmt.Errorf("sender state or bundle changed, preview again")
		}
		if err = unchanged(q.Baseline, base); err != nil {
			return err
		}
		if err = r.Check(db); err != nil {
			return err
		}
		if err = r.writePacket(q.Out, raw); err != nil {
			return err
		}
		p.Preview = false
		return nil
	})
	return p, err
}
func unchanged(file, digest string) error {
	b, err := boundedFile(file, maxPacket)
	if err != nil {
		return err
	}
	if model.Digest(b) != digest {
		return fmt.Errorf("input %s changed during confirmation", file)
	}
	return nil
}
