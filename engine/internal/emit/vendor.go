package emit

import (
	"bytes"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/selection/model"
)

// Dependency records fixed selected inputs. Neither the version nor a
// go.sum entry proves that a local vendor directory came from upstream.
type Dependency struct {
	Module  string   `json:"module"`
	Version string   `json:"version"`
	Name    string   `json:"name"`
	Go      string   `json:"go,omitempty"`
	Imports []string `json:"imports,omitempty"`
	Inputs  string   `json:"inputs"`
}

// Do not merge module graphs. A library may use the host's exact fixed
// set or no dependencies. The original module files stay in its object.
func mountInputs(host, child map[string][]byte) error {
	want, err := parseModule(child["go.mod"])
	if err != nil {
		return err
	} else if len(want.versions) == 0 {
		for name := range child {
			if strings.HasPrefix(name, "vendor/") {
				return fmt.Errorf("unresolved mounted vendor tree")
			}
		}
		return nil
	}
	got, err := parseModule(host["go.mod"])
	if err != nil || want.language != got.language || !maps.Equal(want.versions, got.versions) || len(child["vendor/modules.txt"]) == 0 {
		return fmt.Errorf("standalone library needs the host's fixed module versions")
	}
	for _, files := range []map[string][]byte{child, host} {
		for _, k := range model.Keys(files) {
			if k == "go.sum" || strings.HasPrefix(k, "vendor/") {
				a, ok := child[k]
				b, exists := host[k]
				if !ok || !exists || !bytes.Equal(a, b) {
					return fmt.Errorf("mounted dependency differs at %s", k)
				}
			}
		}
	}
	return nil
}

func external(p string) bool {
	first, _, _ := strings.Cut(p, "/")
	return strings.Contains(first, ".")
}

func manifest(data []byte, versions map[string]string) (map[string]Dependency, error) {
	out := map[string]Dependency{}
	seen := map[string]bool{}
	current, lang := "", ""
	pending := false
	for i, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		switch {
		case !pending && f[0] == "#" && len(f) == 3 && external(f[1]) && model.SafeName(f[1]) && versions[f[1]] == f[2] && !seen[f[1]]:
			current, lang = f[1], ""
			seen[current] = true
			pending = true
		case pending && f[0] == "##" && (len(f) == 2 && f[1] == "explicit" || len(f) == 4 && f[1] == "explicit;" && f[2] == "go"):
			pending = false
			if len(f) == 4 {
				lang = f[3]
			}
		case !pending && len(f) == 1 && current != "" && model.SafeName(f[0]) && (f[0] == current || strings.HasPrefix(f[0], current+"/")) && out[f[0]].Module == "":
			out[f[0]] = Dependency{Module: current, Version: versions[current], Go: lang}
		default:
			return nil, fmt.Errorf("vendor/modules.txt:%d: ambiguous or unmatched selection %q", i+1, line)
		}
	}
	if pending || len(seen) != len(versions) {
		return nil, fmt.Errorf("vendor/modules.txt: missing required module")
	}
	return out, nil
}

// Parse the actual target, never the module cache. An unsupported source,
// native input or reverse edge into the application cannot supply facts.
func (v View) fixedPackages(versions map[string]string) (map[string]Dependency, error) {
	pkgs, err := manifest(v.Files["vendor/modules.txt"].Data, versions)
	if err != nil {
		return nil, err
	}
	var legacy, aggregate bool
	inputs := map[string][]string{}
	for _, name := range model.Keys(v.Files) {
		key, ok := strings.CutPrefix(name, "vendor/")
		if !ok {
			continue
		}
		if NativeInput(name) || strings.HasSuffix(name, "_test.go") || strings.Contains("/"+key, "/vendor/") {
			return nil, fmt.Errorf("%s: unsupported dependency input", name)
		}
		if !strings.HasSuffix(name, ".go") {
			continue
		}
		id := path.Dir(key)
		dep, ok := pkgs[id]
		if !ok || (imports{module: v.Module}).local(id) {
			return nil, fmt.Errorf("%s: ambiguous or undeclared vendor package", name)
		}
		// Older snapshots assigned vendor packages to their own positions.
		// Keep those projections readable without mixing the two ownership modes.
		if v.Files[name].Owner == "." {
			aggregate = true
		} else {
			legacy = true
		}
		if aggregate && legacy {
			return nil, fmt.Errorf("%s: mixed vendor ownership", name)
		}
		facts := inputs[id]
		if err := dep.collect(v, name, pkgs, &facts); err != nil {
			return nil, err
		}
		inputs[id] = facts
		pkgs[id] = dep
	}
	sums := map[string][]string{}
	for line := range strings.SplitSeq(string(v.Files["go.sum"].Data), "\n") {
		if f := strings.Fields(line); len(f) == 3 && versions[f[0]] == strings.TrimSuffix(f[1], "/go.mod") {
			sums[f[0]] = append(sums[f[0]], line)
		}
	}
	for _, id := range model.Keys(pkgs) {
		dep := pkgs[id]
		if _, ok := inputs[id]; !ok {
			return nil, fmt.Errorf("%s: missing fixed vendor source", id)
		}
		slices.Sort(dep.Imports)
		if slices.Contains(dep.Imports, "embed") {
			for _, name := range model.Keys(v.Files) {
				if strings.HasPrefix(name, "vendor/"+id+"/") {
					inputs[id] = append(inputs[id], name+" "+model.Digest(v.Files[name].Data))
				}
			}
		}
		dep.Inputs = model.Digest(model.Encode([]any{dep.Module, dep.Version, dep.Go, sums[dep.Module], inputs[id]}))
		pkgs[id] = dep
	}
	return pkgs, nil
}

func (dep *Dependency) collect(v View, name string, pkgs map[string]Dependency, inputs *[]string) error {
	data := v.Files[name].Data
	f, err := ParseSource(name, data)
	if err != nil {
		return err
	}
	active, err := v.Target.ActiveSource(name, data)
	if err != nil {
		return err
	}
	if !active {
		return nil
	}
	if dep.Name != "" && dep.Name != f.Name.Name {
		return fmt.Errorf("%s: mixed vendor packages", name)
	}
	dep.Name = f.Name.Name
	*inputs = append(*inputs, name+" "+model.Digest(data))
	for _, imp := range f.Imports {
		pkg, err := strconv.Unquote(imp.Path.Value)
		if err != nil || (imports{module: v.Module}).local(pkg) || external(pkg) && pkgs[pkg].Module == "" {
			return fmt.Errorf("%s: unresolved vendor import %s", name, imp.Path.Value)
		}
		if !slices.Contains(dep.Imports, pkg) {
			dep.Imports = append(dep.Imports, pkg)
		}
	}
	return nil
}
