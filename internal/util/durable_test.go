package util

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDurableWriteFailureBoundaries(t *testing.T) {
	for _, before := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "private")
		if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("fixture sync failure")
		parentCalled := false
		err := writePrivateFile(path, []byte("new"), os.Rename, func(f *os.File) error {
			if before {
				return failure
			}
			return f.Sync()
		}, func(p string) error {
			parentCalled = true
			data, err := os.ReadFile(p)
			if err != nil || string(data) != "new" {
				t.Fatal("parent sync preceded publication")
			}
			return failure
		})
		if !errors.Is(err, failure) || parentCalled == before {
			t.Fatal("sync failure not propagated at correct boundary")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		want := "new"
		if before {
			want = "old"
		}
		if string(data) != want {
			t.Fatal("incorrect publication state on sync error")
		}
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil || len(entries) != 1 {
			t.Fatal("temporary file retained")
		}
	}
}

func TestPrivateDirsHandlesNestedAndExistingChains(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a", "b", "c")
	for range 2 {
		if err := MakePrivateDirs(path); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(path, "file"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := MakePrivateDirs(filepath.Join(path, "file", "child")); err == nil {
		t.Fatal("file accepted as directory")
	}
}
