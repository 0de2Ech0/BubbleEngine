package main

import (
	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
)

func example(target string) (any, error) {
	files, err := ShippingFiles()
	if err != nil {
		return nil, err
	}
	names := model.Keys(files)
	if err := model.CheckPaths(names); err != nil {
		return nil, err
	}
	v := emit.View{Files: map[string]emit.File{}}
	for _, name := range names {
		v.Files[name] = emit.File{Name: name, Data: []byte(files[name])}
	}
	if err := Export(target, v); err != nil {
		return nil, err
	}
	return result{"directory": target, "files": names, "recipe": "bubble.json"}, nil
}
