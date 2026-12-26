package policy_test

import (
	"strings"
	"testing"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/fixture"
	"example.org/bubbleengine/internal/selection/model"
)

func verifier() model.Bubble {
	return model.Bubble{ID: "check", Go: "check", Ports: []boundary.Port{{ID: "Verify", Dir: "verify", Sig: "func(int, int, int) (bool, error)"}},
		Examples: []model.Example{{Input: 1, Seen: 1, Want: 1, Verdict: "pass"}, {Input: 1, Seen: 0, Want: 1, Verdict: "reject"}, {Input: -1, Seen: 0, Want: 0, Verdict: "error"}},
		Files: map[string][]byte{"check.go": []byte(`package check
import "errors"
func Verify(n,got,want int)(bool,error){
	if n<0{return false,errors.New("negative input")}
	return got==want,nil
}`)}}
}

func TestCheckerIsAReadableFixedDependency(t *testing.T) {
	db, root := fixture.NativeMinimal()
	ck := db.Put(verifier())
	b := db[root]
	b.Bindings = []model.Binding{{ID: "policy", Timing: "test", Target: "north.Quote", Input: 1, Want: 1, Check: ck}}
	v, err := emit.Render(db, db.Put(b))
	if err != nil {
		t.Fatal(err)
	}
	node := v.Checkers[ck]
	if node == nil || !strings.Contains(string(v.Files[node.Dir+"/zz_bubble_test.go"].Data), "TestVerifierExamples") {
		t.Fatalf("no examples for %s", ck)
	}
	if src := string(v.Files["north/zz_bubble_test.go"].Data); !strings.Contains(src, ".Verify(") || !strings.Contains(src, ck) {
		t.Fatalf("missing actual checker call and version: %s", src)
	}
}

func TestMetaBoundary(t *testing.T) {
	db, root := fixture.NativeMinimal()
	for _, tc := range []struct {
		why    string
		change func(*model.Bubble)
	}{
		{"signature", func(c *model.Bubble) { c.Ports[0].Sig = fixture.IntFunc }},
		{"example", func(c *model.Bubble) { c.Examples = c.Examples[:1] }},
		{"recursive", func(c *model.Bubble) { c.Bindings = []model.Binding{{Target: "self.Verify", Check: "second"}} }},
		{"capability", func(c *model.Bubble) {
			c.Files["io.go"] = []byte("package check\nimport \"os\"\nvar read=os.ReadFile\n")
		}},
	} {
		c := verifier()
		tc.change(&c)
		b := db[root]
		b.Bindings = []model.Binding{{ID: "policy", Timing: "test", Target: "north.Quote", Check: db.Put(c)}}
		_, err := emit.Render(db, db.Put(b))
		if err == nil || !strings.Contains(err.Error(), tc.why) || !strings.Contains(err.Error(), "policy") {
			t.Errorf("want %s and policy, got %v", tc.why, err)
		}
	}
}

func TestCheckerReadsOnlyOneGrantedInput(t *testing.T) {
	for _, tc := range []struct{ allowed, source, why string }{
		{"policy.txt", `raw,err:=ReadRule("policy.txt"); if err!=nil{return false,err}; _=raw`, ""},
		{"", `_,_=ReadRule("policy.txt")`, "permission"},
		{"policy.txt", `_,_=ReadRule("../other.txt")`, "not granted"},
		{"policy.txt", `name:="policy.txt"; _,_=ReadRule(name)`, "literal"},
		{"policy.txt", `go Verify(n,got,want)`, "concurrency"},
		{"policy.txt", `_,_=again(n,got,want)`, "re-entry"},
	} {
		db, root := fixture.NativeMinimal()
		c := verifier()
		c.Read = "policy.txt"
		c.Files[c.Read] = []byte("allow")
		src := strings.Replace(string(c.Files["check.go"]), "return got==want,nil", tc.source+"\nreturn got==want,nil", 1)
		if tc.why == "re-entry" {
			src += "\nfunc again(a,b,c int)(bool,error){return Verify(a,b,c)}"
		}
		c.Files["check.go"] = []byte(src)
		b := db[root]
		b.Bindings = []model.Binding{{ID: "audit", Timing: "test", Target: "north.Quote", Check: db.Put(c), Read: tc.allowed}}
		v, err := emit.Render(db, db.Put(b))
		if tc.why == "" {
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range []string{"north/", v.Checkers[b.Bindings[0].Check].Dir + "/"} {
				found := false
				for name, file := range v.Files {
					if file.Generated && strings.HasPrefix(name, p+"zz_input_") && string(file.Data) == "allow" {
						found = true
					}
				}
				if !found {
					t.Errorf("missing granted input for %s", p)
				}
			}
		} else if err == nil || !strings.Contains(err.Error(), tc.why) || !strings.Contains(err.Error(), "audit") {
			t.Errorf("want %s in audit: %v", tc.why, err)
		}
	}
}

func TestIndependentCheckerOnlyNeedsItsOwnClosure(t *testing.T) {
	db := model.Catalog{}
	ck := db.Put(verifier())
	v, err := emit.Verifier(db, ck)
	if err != nil {
		t.Fatal(err)
	}
	p := v.Checkers[ck]
	if p == nil || !strings.Contains(string(v.Files[p.Dir+"/zz_bubble_test.go"].Data), "TestVerifierExamples") {
		t.Fatal("no verifier test")
	}
	if len(db) != 1 {
		t.Fatal("published driver leaked into catalog")
	}
}
