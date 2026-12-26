package store

import (
	"fmt"
	"maps"

	"example.org/bubbleengine/internal/selection/model"
)

// A proposal can disclose this version, never the local bearer profile.
func (s State) AuthorityAt(actor string) string {
	if s.Team == nil {
		return "local"
	}
	member, ok := s.Team.Members[actor]
	if !ok {
		return ""
	}
	fields := []string{actor, member.Task, member.Scope, member.Revision, member.Limit}
	if member.TestLimit != "" {
		fields = append(fields, member.TestLimit)
	}
	return model.Digest(model.Encode(fields))
}

func (r *Repo) Rebuild(p model.Proposal, actor string) (string, map[string]string, error) {
	if p.Base != r.State.Root || p.Head != r.State.Head() {
		return "", nil, fmt.Errorf("stale proposal baseline")
	}
	if p.Authority == "" || p.Authority != r.State.AuthorityAt(actor) {
		return "", nil, fmt.Errorf("stale proposal authority")
	}
	if team := r.State.Team; team != nil {
		grant := team.Members[actor]
		if !grant.Covers(p.Scope) {
			return "", nil, fmt.Errorf("%s outside scope %s", actor, grant.Scope)
		}
		for _, e := range p.Edits {
			if !grant.Covers(e.At) {
				return "", nil, fmt.Errorf("%s outside scope at %s", actor, e.At)
			}
		}
	}
	for _, edit := range p.Edits {
		for _, ref := range edit.References() {
			if _, err := r.Load(ref); err != nil {
				return "", nil, err
			}
		}
	}
	return r.DB.Compose(p)
}

// Reconstruct the entire reviewed delta under the same writer lock as any
// ordinary submission. No additional editable selection can ride along.
func (r *Repo) checkBatch(e Event) error {
	var item Submission
	if err := r.Note(e.Item, &item); err != nil {
		return err
	}
	if item.Proposal == nil || item.Proposal.Scope != e.Assignment.Slot {
		return fmt.Errorf("wrong compound submission")
	}
	root, pins, err := r.Rebuild(*item.Proposal, e.Assignment.Actor)
	if err != nil {
		return err
	}
	if root != e.Details.Target {
		return fmt.Errorf("staged proposal changed")
	}
	for at := range pins {
		if !r.State.Team.Members[r.Actor].Covers(at) {
			return fmt.Errorf("cannot review %s", at)
		}
	}
	if e.Action == "review" {
		if e.Details.Publish && e.Ref != root {
			return fmt.Errorf("publication differs from compound review")
		}
	} else if root != e.Root || !maps.Equal(pins, e.Selections) || e.Ref != pins[model.Keys(pins)[0]] {
		return fmt.Errorf("apply differs from compound review")
	}
	return nil
}
