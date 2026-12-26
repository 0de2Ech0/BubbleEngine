package provenance

import (
	"maps"
	"slices"
	"testing"

	"example.org/bubbleengine/internal/selection/model"
)

func sampleClosure() (model.Catalog, Selection, string, string) {
	db := model.Catalog{}
	child := db.Put(model.Bubble{ID: "shared", Files: map[string][]byte{"message": []byte("v1")}})
	root := db.Put(model.Bubble{ID: "root", Slots: []model.Slot{{ID: "first", Ref: child}, {ID: "second", Ref: child}}})
	spare := db.Put(model.Bubble{ID: "unused"})
	return db, Selection{Target: root}, child, spare
}

func TestScopeIncludesEveryDependency(t *testing.T) {
	db, s, child, spare := sampleClosure()
	published := map[string]string{s.Target: "local", child: "local", spare: "other"}
	for _, a := range []Access{{}, {Empty: true}, {All: true, Empty: true}, {All: true, Refs: []string{child}}, {Refs: []string{child, child}}, {Refs: []string{"short"}}} {
		if _, err := a.Resolve(published, false); err == nil {
			t.Fatal("invalid sharing scope", a)
		}
	}
	only, err := (Access{Refs: []string{s.Target}}).Resolve(published, false)
	if err != nil {
		t.Fatal(err)
	}
	known := []string{child}
	if _, out, _, denied, err := s.Plan(db, known, only); err == nil || len(out) != 0 || !slices.Equal(denied, known) {
		t.Fatal("parent authorized child", err, denied)
	}
	allowed, err := (Access{All: true}).Resolve(published, false)
	if err != nil {
		t.Fatal(err)
	}
	m, objs, _, _, err := s.Plan(db, known, allowed)
	if err != nil || !slices.Equal(m.Requires, known) || len(m.Objects) != 1 || m.Objects[0].Ref != s.Target || len(objs) != 1 {
		t.Fatal("wrong difference", err, m)
	}
	old := model.Catalog{child: db[child]}
	next, changes, err := s.Verify(m, objs, known, old)
	if err != nil || !slices.Equal(changes.New, []string{s.Target}) || !slices.Equal(changes.Reused, known) || len(next) != 2 || len(old) != 1 {
		t.Fatal("changes or side effects", err, changes)
	}
	m, objs, _, _, err = s.Plan(db, model.Keys(next), allowed)
	if err != nil || len(objs) != 0 || !slices.Equal(m.Requires, model.Keys(next)) {
		t.Fatal("expected empty difference", m, err)
	}
	delete(db, child)
	if _, _, missing, _, err := s.Plan(db, known, allowed); err == nil || !slices.Equal(missing, known) {
		t.Fatal("missing published dependency", err, missing)
	}
}

func TestManifestMustMatchSelectedClosure(t *testing.T) {
	db, s, child, spare := sampleClosure()
	allowed := map[string]bool{s.Target: true, child: true, spare: true}
	m, objs, _, _, err := s.Plan(db, nil, allowed)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Objects) != 2 || len(objs) != 2 {
		t.Fatal("dependency multiplicity", m)
	}
	stored := model.Catalog{child: db[child]}
	missing := maps.Clone(objs)
	delete(missing, child)
	if next, c, err := s.Verify(m, missing, nil, stored); err == nil || next != nil || !slices.Equal(c.Missing, []string{child}) {
		t.Fatal("substituted undisclosed local object", err, c)
	}
	if _, c, err := s.Verify(m, db, nil, stored); err == nil || !slices.Equal(c.Extra, []string{spare}) {
		t.Fatal("unrelated object", err, c)
	}
	duplicate := Difference{Objects: []ObjectRecord{m.Objects[0], m.Objects[0]}}
	if _, _, err := s.Verify(duplicate, objs, nil, stored); err == nil {
		t.Fatal("duplicate manifest accepted")
	}
	if _, _, err := s.Verify(m, objs, []string{child}, stored); err == nil {
		t.Fatal("ignored declared baseline")
	}
	for _, known := range [][]string{{child, child}, {child, s.Target}, {"x"}} {
		if _, _, _, _, err := s.Plan(db, known, allowed); err == nil {
			t.Fatal("invalid baseline", known)
		}
		if _, _, err := s.Verify(m, objs, known, stored); err == nil {
			t.Fatal("invalid baseline at destination", known)
		}
	}
	if len(stored) != 1 {
		t.Fatal("partial verification changed input")
	}
	next, changes, err := s.Verify(m, objs, nil, nil)
	if err != nil || len(next) != 2 || !slices.Equal(changes.New, model.Keys(objs)) {
		t.Fatal("empty receiver", err, changes)
	}
	m.Objects[0].Bytes++
	if _, _, err := s.Verify(m, objs, nil, stored); err == nil {
		t.Fatal("mismatched byte count")
	}
}

func TestHistoryExtendsTheClosure(t *testing.T) {
	db, s, child, spare := sampleClosure()
	s.History = []SourceEvent{{Root: s.Target, Ref: spare}}
	_, _, _, denied, err := s.Plan(db, nil, map[string]bool{s.Target: true, child: true})
	if err == nil || !slices.Equal(denied, []string{spare}) {
		t.Fatal("unchecked historical release", err, denied)
	}
}
