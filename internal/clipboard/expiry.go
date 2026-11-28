package clipboard

import (
	"crypto/sha256"
	"sync"
	"time"
)

// ExpiringCopy provides process-lifetime, best-effort expiration. Only a digest
// is retained until expiry. Read/clear must target the same clipboard backend.
type ExpiringCopy struct {
	mu         sync.Mutex
	timer      *time.Timer
	generation uint64
}

func (c *ExpiringCopy) Remember(text string, ttl time.Duration, read func() (string, error), clear func() error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	generation := c.generation
	if c.timer != nil {
		c.timer.Stop()
	}
	if ttl <= 0 {
		return
	}
	digest := sha256.Sum256([]byte(text))
	c.timer = time.AfterFunc(ttl, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if generation != c.generation {
			return
		}
		current, err := read()
		if err == nil && sha256.Sum256([]byte(current)) == digest {
			_ = clear()
		}
	})
}

func (c *ExpiringCopy) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.generation++
	if c.timer != nil {
		c.timer.Stop()
	}
}
