package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"example.org/be-atlas/internal/analysis"
)

//go:embed index.html
var layout []byte

//go:embed style.css
var style []byte

//go:embed app.js
var script []byte

func render(data json.RawMessage, r analysis.Report) ([]byte, error) {
	// encoding/json escapes HTML-sensitive bytes, including those in raw
	// messages. User strings in the page are text, never executable markup.
	content, err := json.Marshal(map[string]any{"view": data, "report": r})
	if err != nil {
		return nil, err
	}
	page := bytes.Replace(layout, []byte("/*CSS*/"), style, 1)
	page = bytes.Replace(page, []byte("/*SCRIPT*/"), script, 1)
	return bytes.Replace(page, []byte("/*DATA*/"), content, 1), nil
}

func save(file string, data []byte) error {
	dir, err := filepath.EvalSymlinks(filepath.Dir(file))
	if err != nil {
		return err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	for _, part := range strings.Split(filepath.ToSlash(abs), "/") {
		if strings.EqualFold(part, ".bubble") {
			return fmt.Errorf("choose a file outside metadata")
		}
	}
	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}
