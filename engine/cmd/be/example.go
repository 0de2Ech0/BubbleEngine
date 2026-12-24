package main

import (
	"embed"
	"io/fs"
	"strings"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
)

// The .src suffix prevents sample packages entering the engine build.
//
//go:embed demo
var exampleFiles embed.FS

func example(target string) (any, error) {
	v := emit.View{Files: map[string]emit.File{}}
	err := fs.WalkDir(exampleFiles, "demo", func(name string, item fs.DirEntry, err error) error {
		if err != nil || item.IsDir() {
			return err
		}
		data, err := exampleFiles.ReadFile(name)
		if err != nil {
			return err
		}
		file := strings.TrimSuffix(strings.TrimPrefix(name, "demo/"), ".src")
		v.Files[file] = emit.File{Name: file, Data: data}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := Export(target, v); err != nil {
		return nil, err
	}
	return result{"directory": target, "files": model.Keys(v.Files), "recipe": "bubble.json"}, nil
}
