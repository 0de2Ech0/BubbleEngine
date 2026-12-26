package policy

import (
	"fmt"
	"maps"
	"strings"

	"example.org/bubbleengine/internal/selection/model"
)

// Team is repository-local. Neither credentials nor authority are Bubble
// properties. Exporting a snapshot never gives control of the source project.
type Team struct {
	Owner   string           `json:"owner"`
	Members map[string]Grant `json:"members"`
}

type Grant struct {
	TestLimit string `json:"testLimit,omitempty"`
	Limit     string `json:"limit,omitempty"`
	Task      string `json:"task"`
	Scope     string `json:"scope"`
	Digest    string `json:"identityDigest"`
	Revision  string `json:"revision"`
	Review    bool   `json:"review"`
}

// By default an existing bound applies to both execution scopes. The
// owner can explicitly choose a different upper bound for test drivers.
func (g Grant) TestBound() string {
	if g.TestLimit != "" {
		return g.TestLimit
	}
	return g.Limit
}

// Only recognized needs may satisfy a bounded policy. Empty retains the
// original local/unrestricted behavior.
func Allows(limit, need string) bool {
	return limit == "" || limit == "unknown" || need == "pure" || limit == need
}

// ValidLimit recognizes an explicit bound in team grants and advisory queries.
func ValidLimit(limit string) bool {
	return limit == "pure" || limit == "read" || limit == "report" || limit == "unknown"
}

type Assignment struct {
	Actor    string `json:"actor"`
	Revision string `json:"revision"`
	Task     string `json:"task"`
	Slot     string `json:"slot"`
}

func (t Team) Authenticate(name, digest string) (Grant, error) {
	g, ok := t.Members[name]
	if !ok || g.Digest == "" || g.Digest != digest {
		return Grant{}, fmt.Errorf("unknown or revoked identity")
	}
	return g, nil
}

func (g Grant) Covers(slot string) bool {
	if _, err := model.SplitSlot(slot); err != nil {
		return false
	}
	return g.Scope == "." || g.Scope == slot || strings.HasPrefix(slot, g.Scope+"/")
}

func (t Team) Current(a Assignment) error {
	g, ok := t.Members[a.Actor]
	if !ok {
		return fmt.Errorf("authorization revoked for %s", a.Actor)
	}
	if !g.Covers(a.Slot) {
		return fmt.Errorf("%s task %s outside scope %s at %s", a.Actor, a.Task, g.Scope, a.Slot)
	}
	if g.Revision != a.Revision || g.Task != a.Task {
		return fmt.Errorf("stale authorization for %s task %s", a.Actor, a.Task)
	}
	return nil
}

func (t Team) Admit(a Assignment, reviewer string) error {
	if err := t.Current(a); err != nil {
		return err
	}
	if reviewer == a.Actor {
		return fmt.Errorf("independent reviewer required")
	}
	g, ok := t.Members[reviewer]
	if !ok || !g.Review || !g.Covers(a.Slot) {
		return fmt.Errorf("%s cannot review %s within task scope %s", reviewer, a.Slot, g.Scope)
	}
	return nil
}

func (t Team) Change(by, name, action string, g Grant) (Team, error) {
	if t.Owner == "" || by != t.Owner {
		return Team{}, fmt.Errorf("owner required")
	}
	if !model.ValidID(name) || name == t.Owner {
		return Team{}, fmt.Errorf("invalid member or protected owner %q", name)
	}
	t.Members = maps.Clone(t.Members)
	current, ok := t.Members[name]
	for _, limit := range []string{g.Limit, g.TestLimit} {
		if limit != "" && !ValidLimit(limit) {
			return Team{}, fmt.Errorf("expected pure, read, report or unknown effect limit")
		}
	}
	switch action {
	case "grant":
		if ok {
			return Team{}, fmt.Errorf("already authorized: %s", name)
		}
		if !model.ValidID(g.Task) || g.Digest == "" || g.Revision == "" {
			return Team{}, fmt.Errorf("invalid task or identity")
		}
		if _, err := model.SplitSlot(g.Scope); err != nil {
			return Team{}, err
		}
		t.Members[name] = g
	case "narrow":
		next := current
		if g.Limit != "" {
			next.Limit = g.Limit
		}
		if g.TestLimit != "" {
			next.TestLimit = g.TestLimit
		}
		if !ok || !current.Covers(g.Scope) || g.Revision == "" || g.Revision == current.Revision ||
			!Allows(current.Limit, next.Limit) || !Allows(current.TestBound(), next.TestBound()) ||
			current.Scope == g.Scope && current.Limit == next.Limit && current.TestBound() == next.TestBound() {
			return Team{}, fmt.Errorf("expected a narrower scope or effect limit for %s", name)
		}
		next.Scope, next.Revision = g.Scope, g.Revision
		t.Members[name] = next
	case "revoke":
		if !ok {
			return Team{}, fmt.Errorf("unknown member %s", name)
		}
		delete(t.Members, name)
	default:
		return Team{}, fmt.Errorf("unknown membership change %q", action)
	}
	return t, nil
}
