package emit

import (
	"fmt"
	"path"
	"strconv"
	"strings"
	"unicode"

	"example.org/bubbleengine/internal/graph"
)

type docLayout struct {
	projection Projection
	embeds     []embedPattern
}

type embedPattern struct {
	source, pattern string
}

// One go:embed directive can list several bare, quoted or raw patterns.
func (d *docLayout) collect(source, args string) error {
	if d.embeds == nil {
		d.embeds = make([]embedPattern, 0, 4)
	}
	for args = strings.TrimSpace(args); args != ""; args = strings.TrimSpace(args) {
		word := args
		pattern := args
		if args[0] == '"' || args[0] == '`' {
			var err error
			word, err = strconv.QuotedPrefix(args)
			if err != nil {
				return fmt.Errorf("%s: invalid go:embed: %w", source, err)
			}
			pattern, _ = strconv.Unquote(word)
		} else if i := strings.IndexFunc(args, unicode.IsSpace); i >= 0 {
			word, pattern = args[:i], args[:i]
		}
		d.embeds = append(d.embeds, embedPattern{source, pattern})
		args = args[len(word):]
	}
	return nil
}

// A matched directory contributes descendants. Windows resolves literal
// directories case-insensitively before expanding a wildcard. Protect both
// platforms, even when the source file is inactive on this host.
func embedsPath(glob, name string) bool {
	for {
		part, rest, more := strings.Cut(glob, "/")
		elem, tail, nested := strings.Cut(name, "/")
		if ok, _ := path.Match(part, elem); !ok && !strings.EqualFold(part, elem) {
			return false
		}
		if !more || !nested {
			return !more
		}
		glob, name = rest, tail
	}
}

func (d docLayout) matches(file string) (embedPattern, bool) {
	for _, e := range d.embeds {
		if e.matches(file) {
			return e, true
		}
	}
	return embedPattern{}, false
}

func (e embedPattern) matches(file string) bool {
	rel := file
	if dir := path.Dir(e.source); dir != "." {
		var ok bool
		if rel, ok = strings.CutPrefix(file, dir+"/"); !ok {
			return false
		}
	}
	glob := strings.TrimPrefix(e.pattern, "all:")
	return embedsPath(glob, rel) || strings.Contains(glob, "\\") && embedsPath(path.Clean(strings.ReplaceAll(glob, "\\", "/")), rel)
}

// A directory move must not silently add files to, or remove files from,
// another package's resource bundle. Apply the same check to both sides
// of a mount, including declarations for the other supported host.
func (d docLayout) checkAssets(v View, files []string) error {
	if len(d.embeds) == 0 {
		return nil
	}
	packed := map[string]bool{}
	_ = v.Walk(func(p *graph.Position) error { packed[p.Path] = p.Packages != nil; return nil })
	for _, e := range d.embeds {
		source := v.Files[e.source]
		for _, name := range files {
			f := v.Files[name]
			if !packed[source.Owner] && !packed[f.Owner] || !e.matches(name) {
				continue
			}
			if f.Owner != source.Owner {
				return fmt.Errorf("%s: //go:embed %s crosses from %s into %s at %s", e.source, e.pattern, source.Owner, f.Owner, name)
			}
			if !strings.HasSuffix(e.source, "_test.go") && strings.HasPrefix(f.Name, "testdata/") {
				return fmt.Errorf("%s: production embed includes test fixture %s", e.source, name)
			}
		}
	}
	return nil
}

func (d docLayout) place(v *View, p *graph.Position, name string, data []byte) error {
	file := path.Join(p.Dir, name)
	old, taken := v.Files[file]
	if d.projection == AdjacentDocs || taken && !old.Generated {
		return v.add(p, name, data, true)
	}
	// The root is visited first. A full slot path (IDs cannot contain
	// periods) distinguishes repeated names even in a shared directory.
	if _, embedded := d.matches(file); taken || embedded {
		alt := "be_docs/slot." + strings.ReplaceAll(p.Path, "/", ".") + "_doc.md"
		if p == v.Root {
			alt = "be_docs/root." + name
		}
		if e, blocked := d.matches(alt); blocked {
			return fmt.Errorf("%s: //go:embed %s blocks document %s at %s", e.source, e.pattern, file, alt)
		}
		file = alt
	}
	return v.addAt(p, name, file, data, true)
}
