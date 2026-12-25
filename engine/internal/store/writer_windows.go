package store

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// A no-sharing handle excludes writers and is released by Windows on exit.
// The lock file is permanent. Recovery never deletes an existing lock.
func LockWriter(name string) (func(), error) {
	path, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_ALWAYS, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return func() { syscall.CloseHandle(h) }, nil
}

var moveFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileExW")

// Keep the same-directory rename. Request write-through for the object
// names and for the state that makes them visible. Never allow copy/delete.
func replaceMetadata(tmp, file string) error {
	const replaceExisting, writeThrough = 1, 8
	from, err := metadataPath(tmp)
	if err != nil {
		return err
	}
	to, err := metadataPath(file)
	if err != nil {
		return err
	}
	ok, _, cause := moveFileEx.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)), replaceExisting|writeThrough)
	if ok == 0 {
		return &os.LinkError{Op: "MoveFileExW", Old: tmp, New: file, Err: cause}
	}
	return nil
}

func metadataPath(name string) (*uint16, error) {
	full, err := filepath.Abs(name)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasPrefix(full, `\\?\`), strings.HasPrefix(full, `\\.\`):
	case strings.HasPrefix(full, `\\`):
		full = `\\?\UNC\` + full[2:]
	default:
		full = `\\?\` + full
	}
	return syscall.UTF16PtrFromString(full)
}

// Each metadata rename above requests write-through on Windows.
func syncDirectory(string) error { return nil }
