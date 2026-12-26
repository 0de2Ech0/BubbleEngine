package tree

import (
	"fmt"
	"path"
	"slices"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
)

// MissingDocs recognizes only absent, generated Markdown. In particular,
// a missing wrapper cannot turn into an implicit checkout or a new draft.
// Bind managed drafts and untracked names without reading private files.
func MissingDocs(dir string, v emit.View, base string) (map[string]GeneratedFile, string, error) {
	hashes := map[string]string{}
	delta, err := compare(dir, v, hashes)
	if err != nil {
		return nil, "", err
	}
	if len(delta.Generated) > 0 {
		return nil, "", fmt.Errorf("%s: generated file differs, keep current file", delta.Generated[0])
	}
	if err := model.CheckPaths(append(model.Keys(v.Files), delta.Untracked...)); err != nil {
		return nil, "", err
	}
	files := map[string]GeneratedFile{}
	for _, name := range delta.Missing {
		f := v.Files[name]
		if !f.Generated || !generatedDoc(name, f.Data) {
			return nil, "", fmt.Errorf("%s: missing managed file, only generated documents can be repaired", name)
		}
		files[name] = GeneratedFile{f.Owner, model.Digest(f.Data)}
	}
	// A previous adjacent layout may have left a document inside an
	// embedded directory. It is now untracked and must be reviewed by hand.
	for _, name := range model.Keys(v.Files) {
		f := v.Files[name]
		if !f.Generated || !generatedDoc(name, f.Data) || path.Base(name) == f.Name {
			continue
		}
		p, err := v.Root.Find(f.Owner)
		if err != nil {
			return nil, "", err
		}
		prior := path.Join(p.Dir, f.Name)
		if slices.Contains(delta.Untracked, prior) {
			return nil, "", fmt.Errorf("%s: review the previous document path before repair", prior)
		}
	}
	digest := model.Digest(model.Encode([]any{"repair-docs", base, v.Root.Ref, hashes, delta.Untracked, files}))
	return files, digest, nil
}
