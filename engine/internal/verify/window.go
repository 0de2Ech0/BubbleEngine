package verify

import "example.org/bubbleengine/internal/model"

// One reservation per package (and one for the build) still retires the
// entire record before a fresh attempt. Only a successful final check can
// publish it again. A hit never rewrites history or promotes a sibling.
type window struct {
	Environment string               `json:"environment"`
	Current     proof                `json:"current"`
	Previous    *proof               `json:"previous,omitempty"`
	Placements  map[string]placement `json:"placements,omitempty"`
}

// Retain at most one earlier, different set of inputs in this environment.
// The caller checks effects and replays raw events, including on a backstep.
func (p *Plan) lookup(id, key string, data []byte) []byte {
	if len(data) == 0 || p.options.Force {
		return nil
	}
	var w window
	if model.Decode(data, &w) != nil {
		return data // the original single proof is still checked by the caller
	}
	if w.Environment != p.Env.ID || w.Current.Key == "" {
		return nil
	}
	if w.Current.Key == key {
		return model.Encode(w.Current)
	}
	if p.prior == nil {
		p.prior = make(map[string]*proof)
	}
	p.prior[id] = &w.Current
	if id == buildID && string(w.Current.Raw) == buildSuccess {
		p.previous = w.Placements
	}
	if w.Previous != nil && w.Previous.Key == key {
		return model.Encode(w.Previous)
	}
	return nil
}

func (p *Plan) record(id, key string, raw []byte) []byte {
	w := window{Environment: p.Env.ID, Current: proof{key, raw}, Previous: p.prior[id]}
	if id == buildID && p.view.Root != nil {
		for pkg, u := range p.idx.Units {
			if node, err := p.view.Root.Find(u.Owner); err == nil && node.Packages != nil {
				if w.Placements == nil {
					w.Placements = map[string]placement{}
				}
				w.Placements[u.Owner] = placement{pkg, u.Version}
			}
		}
	}
	return model.Encode(w)
}
