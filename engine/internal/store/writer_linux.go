package store

import (
	"os"
	"syscall"
)

// A nonblocking file lock releases automatically on process exit.
func LockWriter(name string) (func(), error) {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

func replaceMetadata(tmp, file string) error { return os.Rename(tmp, file) }

// Persist newly published directory entries before making their index
// durable. A state file by itself must never point to missing objects.
func syncDirectory(dir string) error {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
