package util

import (
	"os"
	"path/filepath"
)

// WritePrivateFile replaces a private file after flushing its contents, then
// syncs its parent on supported platforms. A post-rename error means publication
// occurred but its durability is unknown. Newly created ancestor directories and
// Windows directory publication do not have a full durability guarantee.
func WritePrivateFile(path string, data []byte) error {
	return writePrivateFile(path, data, os.Rename, (*os.File).Sync, SyncParent)
}

// CreatePrivateFile publishes a complete file without replacing a competing name.
func CreatePrivateFile(path string, data []byte) error {
	return writePrivateFile(path, data, os.Link, (*os.File).Sync, SyncParent)
}

func writePrivateFile(path string, data []byte, publish func(string, string) error, syncFile func(*os.File) error, syncParent func(string) error) error {
	if err := MakePrivateDirs(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := syncFile(f); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := publish(f.Name(), path); err != nil {
		return err
	}
	return syncParent(path)
}
