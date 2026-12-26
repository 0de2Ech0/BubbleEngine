package tree

import (
	"fmt"
	"os"
	"path/filepath"

	"example.org/bubbleengine/internal/emit"
	"example.org/bubbleengine/internal/selection/model"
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

// SaveNew flushes a new file without replacing a destination. Public
// snapshots and private transfers choose their own access mode.
func SaveNew(dest string, data []byte, mode os.FileMode) error {
	f, err := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return fmt.Errorf("incomplete output, discard %s: %w", dest, err)
	}
	return nil
}
