package verify

import (
	"fmt"
	"go/parser"
	"go/token"
	"path"
	"slices"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// One unit is a Go test package, including its external test package.
// Imports from its tests matter to this package only. Their own tests
// do not become transitive dependencies of an ordinary import.
type Unit struct {
	Dir         string   `json:"dir"`
	Owner       string   `json:"owner"`
	Version     string   `json:"version"`
	Imports     []string `json:"imports"`
	TestImports []string `json:"testImports"`
	Closure     []string `json:"closure"`
	External    []string `json:"external,omitempty"`
	TestFiles   []string `json:"testFiles"`
	Key         string   `json:"inputs"`
	live        []string
	tests       []string
}

type Index struct {
	target       emit.Target
	active       map[string]bool
	shared       []string
	Dependencies map[string]emit.Dependency `json:"dependencies,omitempty"`
	ToolNeeds    []Requirement              `json:"toolNeeds,omitempty"`
	Effects      map[string]Effect          `json:"effects,omitempty"`
	Units        map[string]*Unit           `json:"packages"`
	Build        string                     `json:"build"`
}

func Analyze(v emit.View) (Index, error) {
	idx := Index{target: v.Target, Dependencies: v.Dependencies, active: map[string]bool{}, Units: map[string]*Unit{}}
	versions := map[string]string{}
	bindings := map[string][]string{}
	if v.Root != nil {
		_ = v.Walk(func(p *graph.Position) error {
			versions[p.Path] = p.Ref
			for _, hook := range p.Hooks {
				bindings[p.Path] = append(bindings[p.Path], hook.Owner.Path+" "+hook.Owner.ID+" "+string(model.Encode(hook.Binding)))
			}
			return nil
		})
	}
	var shared, build []string
	facts := map[string]string{}
	native := false
	for _, name := range model.Keys(v.Files) {
		f := v.Files[name]
		fact := name + " " + model.Digest(f.Data)
		facts[name] = fact
		// Native sources (notably assembly #include) can reach outside
		// their package. Keep the full tree as input in that case.
		if emit.NativeInput(name) {
			native = true
		}
		if name == "go.mod" || name == "go.sum" || strings.HasPrefix(name, "vendor/") {
			shared = append(shared, fact)
			continue
		}
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		active, err := v.Target.ActiveSource(name, f.Data)
		if err != nil {
			return idx, err
		}
		if !active {
			continue
		}
		idx.active[name] = true
		dir := path.Dir(name)
		id := path.Join(v.Module, dir)
		u := idx.Units[id]
		if u == nil {
			u = &Unit{Dir: dir, Owner: f.Owner, Version: versions[f.Owner]}
			idx.Units[id] = u
		} else if u.Owner != f.Owner {
			return idx, fmt.Errorf("package %s has mixed position owners %s and %s", id, u.Owner, f.Owner)
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, f.Data, parser.ImportsOnly|parser.SkipObjectResolution)
		if err != nil {
			return idx, err
		}
		imports := &u.Imports
		if strings.HasSuffix(name, "_test.go") {
			imports = &u.TestImports
			u.TestFiles = append(u.TestFiles, name)
			u.tests = append(u.tests, fact)
		} else {
			u.live = append(u.live, fact)
		}
		for _, im := range file.Imports {
			dep, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				return idx, err
			}
			if !slices.Contains(*imports, dep) {
				*imports = append(*imports, dep)
			}
		}
	}
	// A //go:embed directive may read through nested package boundaries
	// and even consume another package's test files as ordinary data.
	// Conservatively include the whole subtree at each importing package.
	// Only production embeddings propagate to importers and the build.
	for _, name := range model.Keys(facts) {
		fact := facts[name]
		// A delivered file isn't necessarily an input to Go. The module,
		// vendor tree and production sources always are. Generated files
		// follow the same rules. Untracked readers still run via unstable.
		productionFile := name == "go.mod" || name == "go.sum" || strings.HasPrefix(name, "vendor/") ||
			idx.active[name] && !strings.HasSuffix(name, "_test.go")
		if native {
			shared = append(shared, fact)
			productionFile = true
		}
		for dir := path.Dir(name); ; dir = path.Dir(dir) {
			if u := idx.Units[path.Join(v.Module, dir)]; u != nil {
				embedded := slices.Contains(u.Imports, "embed")
				if embedded {
					u.live = append(u.live, fact)
				} else if slices.Contains(u.TestImports, "embed") {
					u.tests = append(u.tests, fact)
				}
				productionFile = productionFile || embedded
			}
			if dir == "." {
				break
			}
		}
		if productionFile {
			build = append(build, fact)
		}
	}
	idx.Build = model.Digest(model.Encode(build))
	idx.shared = shared
	// Aggregate deltas still explain the build. A verified fixed set
	// allows an individual test to depend only on reachable packages.
	if !native && v.Dependencies != nil {
		shared = []string{"fixed vendor", v.Module, v.Language}
	}
	context := model.Digest(model.Encode(shared))
	production := map[string]string{}
	for id, u := range idx.Units {
		slices.Sort(u.Imports)
		slices.Sort(u.TestImports)
		production[id] = model.Digest(model.Encode(u.live))
	}
	for id, u := range idx.Units {
		seen := map[string]string{}
		var external map[string]string
		var follow func(string)
		follow = func(pkg string) {
			if _, ok := seen[pkg]; ok {
				return
			}
			if dep := idx.Units[pkg]; dep != nil {
				seen[pkg] = production[pkg]
				for _, child := range dep.Imports {
					follow(child)
				}
			} else if fixed, ok := idx.Dependencies[pkg]; ok && external[pkg] == "" {
				if external == nil {
					external = map[string]string{}
				}
				external[pkg] = fixed.Inputs
				for _, child := range fixed.Imports {
					follow(child)
				}
			}
		}
		follow(id)
		for _, dep := range u.TestImports {
			follow(dep)
		}
		u.Closure = model.Keys(seen)
		if external != nil {
			u.External = model.Keys(external)
			for dep, digest := range external {
				seen[dep] = digest
			}
		}
		u.Key = model.Digest(model.Encode([]any{context, id, u.Owner, u.Version, bindings[u.Owner], u.tests, seen}))
	}
	if err := idx.effects(v); err != nil {
		return idx, err
	}
	return idx, nil
}

// Compare both closures, including vanished packages and test-only edges.
func Impact(prior, next Index) []string {
	affected := map[string]bool{}
	for id, u := range prior.Units {
		if now := next.Units[id]; now == nil || u.Key != now.Key {
			affected[id] = true
		}
	}
	for id := range next.Units {
		if prior.Units[id] == nil {
			affected[id] = true
		}
	}
	return model.Keys(affected)
}
