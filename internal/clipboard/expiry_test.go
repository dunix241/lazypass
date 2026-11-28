package clipboard

import (
	"testing"
	"time"
)

func TestExpiryOnlyClearsMatchingValue(t *testing.T) {
	for _, current := range []string{"fixture", "replacement"} {
		expiry := &ExpiringCopy{}
		read := make(chan struct{})
		cleared := make(chan struct{}, 1)
		expiry.Remember("fixture", time.Millisecond, func() (string, error) { close(read); return current, nil }, func() error { cleared <- struct{}{}; return nil })
		select {
		case <-read:
		case <-time.After(time.Second):
			t.Fatal("expiry not attempted")
		}
		expiry.Close()
		if (len(cleared) == 1) != (current == "fixture") {
			t.Fatal("clipboard replacement was overwritten or unchanged value retained")
		}
	}
}

func TestExpiryCloseCancelsPendingRead(t *testing.T) {
	expiry := &ExpiringCopy{}
	expiry.Remember("fixture", time.Hour, func() (string, error) { t.Error("closed expiry read clipboard"); return "", nil }, func() error { return nil })
	expiry.Close()
}
