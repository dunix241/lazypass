package util

import (
	"os"
	"path/filepath"
)

// MakePrivateDirs publishes each missing ancestor from the top down. Existing
// directories are not chmodded; errors stop before dependent files are written.
func MakePrivateDirs(path string) error {
	info, err := os.Stat(path)
	if err == nil {
		if !info.IsDir() {
			return &os.PathError{Op: "mkdir", Path: path, Err: os.ErrExist}
		}
		parent := filepath.Dir(path)
		if parent == path {
			return nil
		}
		if err := MakePrivateDirs(parent); err != nil {
			return err
		}
		return SyncParent(path)
	}
	if !os.IsNotExist(err) {
		return err
	}
	parent := filepath.Dir(path)
	if err := MakePrivateDirs(parent); err != nil {
		return err
	}
	if err := os.Mkdir(path, 0700); err != nil && !os.IsExist(err) {
		return err
	}
	return SyncParent(path)
}

func SyncParent(path string) error {
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return SyncDirectory(dir)
}

// SyncRootParent preserves os.Root confinement when syncing publication names.
func SyncRootParent(root *os.Root, path string) error {
	dir, err := root.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return SyncDirectory(dir)
}
