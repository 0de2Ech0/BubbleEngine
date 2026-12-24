package policy

import (
	"strings"
	"testing"
)

func TestPrivilegesAreNamedScopedAndRevocable(t *testing.T) {
	owner := Grant{Task: "manage", Scope: ".", Digest: "oa", Revision: "1", Review: true}
	writer := Grant{Task: "price", Scope: "shop", Digest: "wa", Revision: "2"}
	reviewer := Grant{Task: "qa", Scope: "shop", Digest: "ra", Revision: "3", Review: true}
	team := Team{Owner: "owner", Members: map[string]Grant{"owner": owner, "alice": writer, "bob": reviewer}}
	if _, err := team.Authenticate("bob", "wa"); err == nil {
		t.Fatal("identity was a bare name")
	}
	if _, err := team.Authenticate("alice", "wa"); err != nil {
		t.Fatal(err)
	}
	work := Assignment{Actor: "alice", Revision: "2", Task: "price", Slot: "shop/north"}
	if err := team.Admit(work, "bob"); err != nil {
		t.Fatal(err)
	}
	if err := team.Admit(work, "alice"); err == nil || !strings.Contains(err.Error(), "independent") {
		t.Fatal(err)
	}
	if writer.Covers("shopping") || writer.Covers(".") || !writer.Covers("shop/north") {
		t.Fatal("path segment mismatch")
	}
	shorter, err := team.Change("owner", "alice", "narrow", Grant{Scope: "shop/south", Revision: "4"})
	if err != nil {
		t.Fatal(err)
	}
	if err := shorter.Admit(work, "bob"); err == nil || !strings.Contains(err.Error(), "scope") {
		t.Fatal(err)
	}
	revoked, err := team.Change("owner", "alice", "revoke", Grant{})
	if err != nil {
		t.Fatal(err)
	}
	if err := revoked.Admit(work, "bob"); err == nil || !strings.Contains(err.Error(), "revoked") {
		t.Fatal(err)
	}
	if err := team.Admit(work, "bob"); err != nil {
		t.Fatal("mutated original team", err)
	}
	if _, err := team.Change("alice", "bob", "revoke", Grant{}); err == nil {
		t.Fatal("writer administers")
	}
	if _, err := team.Change("owner", "owner", "revoke", Grant{}); err == nil {
		t.Fatal("orphaned team")
	}
	if _, err := team.Change("owner", "alice", "narrow", Grant{Scope: ".", Revision: "4"}); err == nil {
		t.Fatal("scope grew")
	}
}

func TestScopeAndBothEffectBoundsNarrowTogether(t *testing.T) {
	g := Grant{Scope: ".", Limit: "read", Review: true, Revision: "1", Task: "prices", Digest: "active"}
	team := Team{Owner: "owner", Members: map[string]Grant{"dev": g}}
	if g.TestBound() != "read" {
		t.Fatal("implicit grant must be no wider than the declared limit")
	}
	before := Assignment{Actor: "dev", Revision: g.Revision, Task: g.Task, Slot: "."}
	next, err := team.Change("owner", "dev", "narrow", Grant{Scope: ".", Limit: "pure", TestLimit: "read", Revision: "2"})
	if err != nil {
		t.Fatal(err)
	}
	current := next.Members["dev"]
	if current.Limit != "pure" || current.TestBound() != "read" || current.Digest != "active" || next.Current(before) == nil {
		t.Fatal(current)
	}
	for _, wider := range []Grant{
		{Scope: "shop", Limit: "read", Revision: "3"},
		{Scope: "shop", TestLimit: "unknown", Revision: "3"},
		{Scope: ".", TestLimit: "read", Revision: "3"},
		{Scope: "shop", TestLimit: "any", Revision: "3"},
	} {
		if _, err := next.Change("owner", "dev", "narrow", wider); err == nil {
			t.Fatal(wider)
		}
	}
}
