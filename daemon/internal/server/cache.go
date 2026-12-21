package server

import (
	"context"
	"sync"
	"time"
)

// ttlCache memoises slow upstream calls for a while. Concurrent callers of the
// same key share one load; failed loads aren't cached.
type ttlCache struct {
	mu      sync.Mutex
	entries map[string]*cacheEntry
}

type cacheEntry struct {
	done    chan struct{}
	val     any
	err     error
	expires time.Time
}

func newTTLCache() *ttlCache {
	return &ttlCache{entries: map[string]*cacheEntry{}}
}

func (c *ttlCache) get(ctx context.Context, key string, ttl time.Duration, load func(context.Context) (any, error)) (any, error) {
	c.mu.Lock()
	e, ok := c.entries[key]
	if ok {
		select {
		case <-e.done:
			if time.Now().After(e.expires) {
				ok = false
			}
		default:
		}
	}
	if !ok {
		e = &cacheEntry{done: make(chan struct{})}
		c.entries[key] = e
		if len(c.entries) > 1000 {
			c.pruneLocked()
		}
		c.mu.Unlock()
		e.val, e.err = load(ctx)
		e.expires = time.Now().Add(ttl)
		close(e.done)
		if e.err != nil {
			c.mu.Lock()
			if c.entries[key] == e {
				delete(c.entries, key)
			}
			c.mu.Unlock()
		}
		return e.val, e.err
	}
	c.mu.Unlock()
	select {
	case <-e.done:
		return e.val, e.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// clear drops everything, e.g. after a request changes what's available.
func (c *ttlCache) clear() {
	c.mu.Lock()
	c.entries = map[string]*cacheEntry{}
	c.mu.Unlock()
}

func (c *ttlCache) pruneLocked() {
	now := time.Now()
	for k, e := range c.entries {
		select {
		case <-e.done:
			if now.After(e.expires) {
				delete(c.entries, k)
			}
		default:
		}
	}
}
