package tree

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"go/ast"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

type Intake struct {
	Root      string                   `json:"root"`
	Module    string                   `json:"module"`
	Packages  []Package                `json:"packages"`
	Files     map[string]string        `json:"files"`
	Generated map[string]GeneratedFile `json:"generated"`
	Excluded  []string                 `json:"excluded"`
	Digest    string                   `json:"digest,omitempty"`
}

type GeneratedFile struct {
	Slot   string `json:"slot"`
	SHA256 string `json:"sha256"`
}

type Package struct {
	Dir   string          `json:"dir"`
	Slot  string          `json:"slot"`
	Ref   string          `json:"ref"`
	Ports []boundary.Port `json:"ports"`
	Tests []string        `json:"tests"`
}

func ignored(name string) bool {
	base := strings.ToLower(name)
	if strings.HasPrefix(base, ".") && base != ".gitignore" {
		return true
	}
	switch path.Ext(base) {
	case ".exe", ".dll", ".so", ".dylib", ".test", ".o", ".a", ".pem", ".p12", ".pfx", ".key", ".out":
		return true
	}
	return base == "node_modules" || base == "id_rsa" || base == "id_ed25519" || base == "id_ecdsa"
}

// A Go executable often has no suffix. Preserve ordinary binary resources.
func localArtifact(b []byte) bool {
	if bytes.HasPrefix(b, []byte("\x7fELF")) {
		return true
	}
	if len(b) >= 64 && bytes.HasPrefix(b, []byte("MZ")) {
		off := binary.LittleEndian.Uint32(b[60:])
		if uint64(off)+4 <= uint64(len(b)) && bytes.HasPrefix(b[off:], []byte("PE\x00\x00")) {
			return true
		}
	}
	first, _, _ := bytes.Cut(b, []byte("\n"))
	first = bytes.TrimSpace(first)
	return bytes.HasPrefix(first, []byte("-----BEGIN ")) &&
		bytes.HasSuffix(first, []byte(" PRIVATE KEY-----"))
}

func generatedDoc(name string, data []byte) bool {
	return strings.HasSuffix(name, "_doc.md") && bytes.HasPrefix(data, []byte(emit.DocHeader))
}

func sourceFiles(dir string) (map[string][]byte, []string, error) {
	data := map[string][]byte{}
	excluded := []string{}
	err := filepath.WalkDir(dir, func(file string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == dir {
			if !e.IsDir() {
				return fmt.Errorf("expected project directory")
			}
			return nil
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		name := filepath.ToSlash(rel)
		if name == ".bubble" && e.IsDir() {
			return filepath.SkipDir
		}
		if ignored(e.Name()) {
			excluded = append(excluded, name)
			if e.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !model.SafeName(name) {
			return fmt.Errorf("unsafe path %q", name)
		}
		if e.IsDir() {
			return nil
		}
		if !e.Type().IsRegular() {
			return fmt.Errorf("%s: refusing link or special file", name)
		}
		switch e.Name() {
		case "go.mod":
			if name != "go.mod" {
				return fmt.Errorf("%s: nested module", name)
			}
		case "zz_bubble.go", "zz_bubble_test.go":
			return fmt.Errorf("%s: reserved generated file, use a snapshot to restore identities", name)
		}
		b, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		if generatedDoc(name, b) {
			return fmt.Errorf("%s: reserved generated file, use a snapshot to restore identities", name)
		}
		if localArtifact(b) {
			excluded = append(excluded, name)
			return nil
		}
		data[name] = b
		return nil
	})
	return data, excluded, err
}

func slotID(dir string, used map[string]bool) string {
	id := "root"
	if dir != "." {
		id = strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
				return r
			}
			return '_'
		}, strings.ToLower(dir))
	}
	if !model.ValidID(id) || id == "self" {
		id = "pkg_" + id
	}
	orig := id
	for i := 2; used[id]; i++ {
		id = fmt.Sprintf("%s_%d", orig, i)
	}
	used[id] = true
	return id
}

// PreviewGo preserves original package boundaries and byte strings. Source
// imports stay native. Only disclosed functions become stable named ports.
func PreviewGo(dir, id string, db model.Catalog) (Intake, error) {
	return PreviewImport(dir, id, db, false)
}

// A portable intake must still project every input byte back to its
// original place. Its preview commits to the actual packed versions.
func PreviewImport(dir, id string, db model.Catalog, portable bool) (Intake, error) {
	var plan Intake
	if !model.ValidID(id) {
		return plan, fmt.Errorf("invalid project id %q", id)
	}
	files, excluded, err := sourceFiles(dir)
	if err != nil {
		return plan, err
	}
	plan.Files = map[string]string{}
	plan.Excluded = excluded
	_, fixed := files["vendor/modules.txt"]
	packages := map[string]*model.Bubble{}
	tests := map[string][]string{}
	for _, name := range model.Keys(files) {
		data := files[name]
		plan.Files[name] = model.Digest(data)
		if !strings.HasSuffix(name, ".go") || fixed && strings.HasPrefix(name, "vendor/") {
			continue
		}
		file, err := emit.ParseSource(name, data)
		if err != nil {
			return plan, err
		}
		active, err := emit.Host.ActiveSource(name, data)
		if err != nil {
			return plan, err
		}
		folder := path.Dir(name)
		b := packages[folder]
		if b == nil {
			b = &model.Bubble{Files: map[string][]byte{}}
			packages[folder] = b
		}
		if !active {
			continue
		}
		pkg := file.Name.Name
		if strings.HasSuffix(name, "_test.go") {
			tests[folder] = append(tests[folder], name)
			continue
		}
		if b.Go != "" && b.Go != pkg {
			return plan, fmt.Errorf("mixed packages in %s", folder)
		}
		b.Go = pkg
		if strings.HasPrefix(folder, "vendor/") {
			continue
		}
		for _, decl := range file.Decls {
			f, ok := decl.(*ast.FuncDecl)
			if ok && f.Recv == nil && f.Type.TypeParams == nil && token.IsExported(f.Name.Name) {
				b.Ports = append(b.Ports, boundary.Port{ID: f.Name.Name, Dir: "give", Sig: emit.Signature(f.Type)})
			}
		}
	}
	if len(packages) == 0 {
		return plan, fmt.Errorf("no Go package found")
	}
	root := &model.Bubble{ID: id, Files: map[string][]byte{}}
	if len(packages) == 1 && packages["."] != nil {
		root = packages["."]
		root.ID = id
	}
	// Resources, fixtures and docs travel with the nearest owning package.
	// A module's aggregate dependency files remain at the root.
	for _, name := range model.Keys(files) {
		owner := root
		local := name
		if name != "go.mod" && name != "go.sum" && !(fixed && strings.HasPrefix(name, "vendor/")) {
			for folder := path.Dir(name); ; folder = path.Dir(folder) {
				if b := packages[folder]; b != nil {
					owner = b
					local = strings.TrimPrefix(name, folder+"/")
					break
				}
				if folder == "." {
					break
				}
			}
		}
		owner.Files[local] = files[name]
	}
	used := map[string]bool{}
	for _, folder := range model.Keys(packages) {
		b := packages[folder]
		if b.Go == "" {
			return plan, fmt.Errorf("%s: missing production package", folder)
		}
		sort.Slice(b.Ports, func(i, j int) bool { return b.Ports[i].ID < b.Ports[j].ID })
		at := "."
		if b != root {
			at = slotID(folder, used)
			b.ID = id + "_" + at
			root.Slots = append(root.Slots, model.Slot{ID: at, Dir: folder, Ref: db.Put(*b)})
		}
		plan.Packages = append(plan.Packages, Package{folder, at, db.Put(*b), b.Ports, tests[folder]})
	}
	plan.Root = db.Put(*root)
	v, err := emit.Render(db, plan.Root)
	if err != nil {
		return plan, err
	}
	if portable {
		plan.Root, err = emit.Pack(db, v)
		if err != nil {
			return plan, err
		}
		v, err = emit.Render(db, plan.Root)
		if err != nil {
			return plan, err
		}
		for i, p := range plan.Packages {
			ref, err := db.At(plan.Root, p.Slot)
			if err != nil {
				return plan, err
			}
			plan.Packages[i].Ref = ref
			plan.Packages[i].Ports = db[ref].Ports
		}
	}
	plan.Generated = map[string]GeneratedFile{}
	for _, name := range model.Keys(v.Files) {
		f := v.Files[name]
		if _, ok := files[name]; ok {
			continue
		}
		if !f.Generated || !generatedDoc(name, f.Data) {
			return plan, fmt.Errorf("%s: unexpected generated path during intake", name)
		}
		plan.Generated[name] = GeneratedFile{f.Owner, model.Digest(f.Data)}
	}
	for _, name := range model.Keys(files) {
		if Fingerprint(v, name) != plan.Files[name] {
			return plan, fmt.Errorf("%s: intake changed file", name)
		}
	}
	plan.Module = v.Module
	plan.Digest = model.Digest(model.Encode(plan))
	return plan, nil
}
