//go:build !windows

package util

import "os"

// SyncDirectory persists published names on filesystems supporting directory
// fsync. Unsupported filesystems return an error rather than claiming durability.
func SyncDirectory(directory *os.File) error { return directory.Sync() }

const SyncOpenFlags = os.O_RDONLY
