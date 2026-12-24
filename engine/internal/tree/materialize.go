package tree

import (
	"fmt"
	"os"
	"path/filepath"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/model"
)

func EnsureDir(dir string) error {
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s: expected a real directory", dir)
	}
	return nil
}

func WriteTree(dir string, view emit.View) error {
	for _, name := range model.Keys(view.Files) {
		file, err := CheckedPath(dir, name)
		if err != nil {
			return err
		}
		if err := EnsureDir(filepath.Dir(file)); err != nil {
			return err
		}
		out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		_, err = out.Write(view.Files[name].Data)
		if closeErr := out.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			return err
		}
	}
	return nil
}
