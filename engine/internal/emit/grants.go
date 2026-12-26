package emit

import (
	"bytes"
	"fmt"
	"path"

	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

func inputName(p *graph.Position) string {
	return "zz_input_" + model.Digest([]byte(p.Ref)) + ".txt"
}

// Each package is its own Go test working directory. Give that invocation
// its declared immutable fixture. No path is resolved through a parent,
// an environment variable, a BE process or a shared mutable directory.
func (v *View) grant(target, checker *graph.Position) error {
	return checker.Walk(func(p *graph.Position) error {
		if p.Read == "" || p.Go == "" {
			return nil
		}
		name := inputName(p)
		data := p.Files[p.Read]
		if f, ok := v.Files[path.Join(target.Dir, name)]; ok && f.Generated && f.Owner == target.Path && bytes.Equal(data, f.Data) {
			return nil
		}
		return v.add(target, name, data, true)
	})
}

func (v *View) grantCode(p *graph.Position) error {
	f := goFile{pkg: p.Go}
	osPkg, fmtPkg, shaPkg := f.use("os"), f.use("fmt"), f.use("crypto/sha256")
	fmt.Fprintf(&f.body, "func ReadRule(name string) ([]byte,error) {\n")
	fmt.Fprintf(&f.body, "if name!=%q{return nil,%s.Errorf(\"read not granted: %%q\",name)}\n", p.Read, fmtPkg)
	fmt.Fprintf(&f.body, "const input = %q\n", inputName(p))
	fmt.Fprintf(&f.body, "info,err:=%s.Lstat(input)\nif err!=nil{return nil,err}\n", osPkg)
	fmt.Fprintf(&f.body, "if !info.Mode().IsRegular(){return nil,%s.Errorf(\"invalid rule input %%s\",name)}\n", fmtPkg)
	fmt.Fprintf(&f.body, "data,err:=%s.ReadFile(input)\nif err!=nil{return nil,err}\n", osPkg)
	fmt.Fprintf(&f.body, "if %s.Sprintf(\"%%x\",%s.Sum256(data))!=%q{return nil,%s.Errorf(\"rule input %%s changed\",name)}\n",
		fmtPkg, shaPkg, model.Digest(p.Files[p.Read]), fmtPkg)
	f.body.WriteString("return data,nil\n}\n")
	data, err := f.bytes()
	if err != nil {
		return err
	}
	return v.add(p, "zz_bubble_read.go", data, true)
}
