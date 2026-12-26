package emit

import (
	"fmt"
	"go/token"
	"go/types"
	"path"
	"slices"
	"strconv"
	"strings"

	"example.org/bubbleengine/internal/boundary"
	"example.org/bubbleengine/internal/gosyntax"
	"example.org/bubbleengine/internal/graph"
	"example.org/bubbleengine/internal/selection/model"
)

// API describes the meaning of one port in one fixed module. A dependency
// may change this description without changing the port's spelling or pin.
type API struct {
	Direction string            `json:"direction"`
	Identity  string            `json:"identity"`
	Types     map[string]string `json:"types,omitempty"`
	Failures  map[string]string `json:"failures,omitempty"`
	Unknown   string            `json:"unknown,omitempty"`
}

func (u *universe) signatureType(p *graph.Position, q boundary.Port) (*types.Signature, error) {
	scope := types.NewPackage("comparison", "comparison")
	for _, alias := range model.Keys(q.Imports) {
		dep, err := u.Import(q.Imports[alias])
		if err != nil {
			return nil, err
		}
		scope.Scope().Insert(types.NewPkgName(token.NoPos, scope, alias, dep))
	}
	value, err := types.Eval(token.NewFileSet(), scope, token.NoPos, q.Sig)
	if err == nil {
		if sig, ok := value.Type.(*types.Signature); ok && value.IsType() {
			return sig, nil
		}
	}
	// Native offers may mention package-local types or use ordinary Go
	// outside the generated subset. Look up their actual declaration.
	if len(q.Imports) == 0 && p != nil && p.Go != "" {
		pkg, problem := u.Import(path.Join(u.view.Module, p.Dir))
		if problem != nil {
			return nil, problem
		}
		name := q.ID
		if q.Impl != "" {
			name = q.Impl
		}
		if fn, ok := pkg.Scope().Lookup(name).(*types.Func); ok {
			return fn.Type().(*types.Signature), nil
		}
	}
	return nil, fmt.Errorf("unresolved signature %s", gosyntax.Key(q))
}

// Use nominal identity for a named type. Queue its definition for a
// separate structural comparison, keeping recursive types finite.
type vocabulary struct {
	pending map[string]*types.Named
	unknown string
	// Only a transition between two proven placements uses these names.
	// Public Go surfaces always report the actual package paths.
	nominal map[string]string
}

func (v *vocabulary) spell(t types.Type) string {
	switch x := types.Unalias(t).(type) {
	case *types.Basic:
		if x.Kind() != types.Invalid && x.Kind() != types.UnsafePointer {
			return types.Typ[x.Kind()].Name()
		}
	case *types.Named:
		obj := x.Obj()
		if obj.Pkg() == nil {
			return obj.Name()
		}
		if x.TypeArgs().Len() != 0 {
			break
		}
		pkg := obj.Pkg().Path()
		if name := v.nominal[pkg]; name != "" {
			pkg = name
		}
		key := strconv.Quote(pkg) + "." + obj.Name()
		v.pending[key] = x
		return key
	case *types.Pointer:
		return "*" + v.spell(x.Elem())
	case *types.Slice:
		return "[]" + v.spell(x.Elem())
	case *types.Array:
		return fmt.Sprintf("[%d]%s", x.Len(), v.spell(x.Elem()))
	case *types.Map:
		return "map[" + v.spell(x.Key()) + "]" + v.spell(x.Elem())
	case *types.Signature:
		if x.TypeParams().Len() != 0 {
			break
		}
		params := make([]string, x.Params().Len())
		for i := range params {
			field := x.Params().At(i).Type()
			if x.Variadic() && i == len(params)-1 {
				slice, ok := types.Unalias(field).(*types.Slice)
				if !ok {
					v.unknown = "unresolved variadic element"
					return "?"
				}
				params[i] = "..." + v.spell(slice.Elem())
			} else {
				params[i] = v.spell(field)
			}
		}
		results := make([]string, x.Results().Len())
		for i := range results {
			results[i] = v.spell(x.Results().At(i).Type())
		}
		return "func(" + strings.Join(params, ", ") + ") (" + strings.Join(results, ", ") + ")"
	case *types.Struct:
		fields := make([]string, x.NumFields())
		for i := range fields {
			f := x.Field(i)
			name := f.Id()
			if f.Embedded() {
				name = "embedded " + name
			}
			fields[i] = name + " " + v.spell(f.Type())
			if x.Tag(i) != "" {
				fields[i] += " " + strconv.Quote(x.Tag(i))
			}
		}
		return "struct{" + strings.Join(fields, ", ") + "}"
	case *types.Interface:
		if x.Empty() {
			return "interface{}"
		}
	}
	v.unknown = "type outside the supported Go comparison"
	return "?"
}

func (v *vocabulary) definitions() map[string]string {
	out := map[string]string{}
	for len(out) < len(v.pending) {
		for _, key := range model.Keys(v.pending) {
			if _, ok := out[key]; ok {
				continue
			}
			t := v.pending[key]
			var methods []string
			for i := 0; i < t.NumMethods(); i++ {
				m := t.Method(i)
				if !m.Exported() {
					continue
				}
				sig := m.Type().(*types.Signature)
				name := m.Name()
				if _, ok := types.Unalias(sig.Recv().Type()).(*types.Pointer); ok {
					name = "*" + name
				}
				methods = append(methods, name+" "+v.spell(sig))
			}
			slices.Sort(methods)
			out[key] = strings.Join(append([]string{v.spell(t.Underlying())}, methods...), " | ")
		}
	}
	return out
}

func (u *universe) identity(p *graph.Position, q boundary.Port) (string, *vocabulary, error) {
	sig, err := u.signatureType(p, q)
	if err != nil {
		return "", nil, err
	}
	v := &vocabulary{pending: map[string]*types.Named{}, nominal: u.nominal}
	id := v.spell(sig)
	if v.unknown != "" {
		return "", nil, fmt.Errorf("%s: %s", gosyntax.Key(q), v.unknown)
	}
	return id, v, nil
}

func Interfaces(v View) map[string]map[string]API {
	u := universe{view: v}
	out := map[string]map[string]API{}
	_ = v.Root.Walk(func(p *graph.Position) error {
		ports := map[string]API{}
		for _, q := range p.Interface() {
			a := API{Direction: q.Dir}
			id, voc, err := u.identity(p, q)
			if err != nil {
				a.Identity, a.Unknown = gosyntax.Key(q), err.Error()
			} else {
				a.Identity = id
				a.Failures = map[string]string{}
				for _, f := range q.Failures {
					i := strings.LastIndexByte(f.Code, '.')
					if i <= 0 {
						voc.unknown = "unresolved failure code"
						break
					}
					pkg, err := u.Import(f.Code[:i])
					if err != nil {
						voc.unknown = err.Error()
						break
					}
					c, ok := pkg.Scope().Lookup(f.Code[i+1:]).(*types.Const)
					if !ok {
						voc.unknown = "unresolved failure code"
						break
					}
					a.Failures[f.ID] = fmt.Sprintf("%s %s=%s repeat=%t max=%d recover=%t", f.Code, voc.spell(c.Type()), c.Val().ExactString(), f.RepeatSafe, f.MaxAttempts, f.MayRecover)
				}
				a.Types = voc.definitions()
				a.Unknown = voc.unknown
			}
			ports[q.ID] = a
		}
		out[p.Path] = ports
		return nil
	})
	return out
}
