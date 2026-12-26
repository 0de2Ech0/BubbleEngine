package policy

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// EditBinding changes the owner, not the currently selected provider.
// Withdrawal is an explicit, verified operation with its own history entry.
func EditBinding(b model.Bubble, action string, rule model.Binding) (model.Bubble, error) {
	idx := slices.IndexFunc(b.Bindings, func(h model.Binding) bool { return h.ID == rule.ID })
	switch action {
	case "bind":
		if idx >= 0 {
			return model.Bubble{}, fmt.Errorf("binding %s already exists", rule.ID)
		}
		b.Bindings = append(slices.Clone(b.Bindings), rule)
	case "unbind":
		if idx < 0 {
			return model.Bubble{}, fmt.Errorf("no binding %s", rule.ID)
		}
		b.Bindings = slices.Delete(slices.Clone(b.Bindings), idx, idx+1)
	default:
		return model.Bubble{}, fmt.Errorf("unknown binding action %s", action)
	}
	return b, nil
}

// Whether selecting the root or a subtree, each consumer keeps its
// downstream requirements. Self checks follow the provider.
func lostRequirements(owner, candidate *graph.Position, edits ...model.Edit) []string {
	var missing []string
	for _, rule := range owner.Bindings {
		if rule.Timing == "architecture" || strings.HasPrefix(rule.Target, "self.") {
			continue
		}
		if candidate != nil && candidate.ID == owner.ID && slices.ContainsFunc(candidate.Bindings, rule.Equal) {
			continue
		}
		if slices.ContainsFunc(edits, func(e model.Edit) bool {
			return e.At == owner.Path && e.Binding != nil && e.Binding.Before != nil && rule.Equal(*e.Binding.Before)
		}) {
			continue
		}
		missing = append(missing, path.Join(owner.Path, rule.ID)+" on "+rule.Target)
	}
	return missing
}
