package util

import "os"

// Windows does not provide POSIX directory fsync through os.File.Sync.
// File contents are flushed; directory publication remains best effort.
func SyncDirectory(_ *os.File) error { return nil }

// FlushFileBuffers requires a writable handle on Windows.
const SyncOpenFlags = os.O_RDWR
