// Package shiptemplate supplies the selected offline shipping example.
package shiptemplate

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"
)

// The build suffix keeps Go inputs out of the host module. Embed every
// resource here so changing this selection needs no new CLI logic.
//
//go:embed all:sample
var template embed.FS

// Files returns a fresh copy by portable output path.
func Files() (map[string]string, error) {
	return unpack(template)
}

func unpack(source fs.FS) (map[string]string, error) {
	files := map[string]string{}
	err := fs.WalkDir(source, "sample", func(name string, item fs.DirEntry, err error) error {
		if err != nil || item.IsDir() {
			return err
		}
		key := strings.TrimSuffix(strings.TrimPrefix(name, "sample/"), ".src")
		if _, ok := files[key]; ok {
			return fmt.Errorf("duplicate template path %q", key)
		}
		data, err := fs.ReadFile(source, name)
		if err != nil {
			return err
		}
		files[key] = string(data)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if files["bubble.json"] == "" {
		return nil, fmt.Errorf("template requires bubble.json")
	}
	return files, nil
}
