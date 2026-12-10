package bookcatalog

import (
	"context"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// keyPrefix starts every Redis key this package writes.
const keyPrefix = "bloem:bookcatalog:"

// cache stores short-lived JSON values: search results, charts, result
// records and cover keys. A failed read or write only costs a cache miss.
type cache interface {
	Get(ctx context.Context, key string) ([]byte, bool)
	Set(ctx context.Context, key string, val []byte, ttl time.Duration)
	// SetMany writes several values with one ttl, in one round trip where
	// the store allows it.
	SetMany(ctx context.Context, items []cacheItem, ttl time.Duration)
}

// cacheItem is one value for SetMany.
type cacheItem struct {
	key string
	val []byte
}

// redisCache keeps values in Redis, so every node shares them.
type redisCache struct{ rdb *redis.Client }

func (c redisCache) Get(ctx context.Context, key string) ([]byte, bool) {
	b, err := c.rdb.Get(ctx, keyPrefix+key).Bytes()
	if err != nil {
		return nil, false
	}
	return b, true
}

func (c redisCache) Set(ctx context.Context, key string, val []byte, ttl time.Duration) {
	_ = c.rdb.Set(ctx, keyPrefix+key, val, ttl).Err()
}

func (c redisCache) SetMany(ctx context.Context, items []cacheItem, ttl time.Duration) {
	if len(items) == 0 {
		return
	}
	_, _ = c.rdb.Pipelined(ctx, func(p redis.Pipeliner) error {
		for _, it := range items {
			p.Set(ctx, keyPrefix+it.key, it.val, ttl)
		}
		return nil
	})
}

// maxMemEntries bounds the in-process cache; past it, expired entries go first.
const maxMemEntries = 20000

// memCache is the in-process cache for a node without Redis.
type memCache struct {
	now func() time.Time
	mu  sync.Mutex
	m   map[string]memEntry
}

type memEntry struct {
	val     []byte
	expires time.Time
}

func newMemCache(now func() time.Time) *memCache {
	return &memCache{now: now, m: map[string]memEntry{}}
}

func (c *memCache) Get(_ context.Context, key string) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok {
		return nil, false
	}
	if !c.now().Before(e.expires) {
		delete(c.m, key)
		return nil, false
	}
	return e.val, true
}

func (c *memCache) Set(_ context.Context, key string, val []byte, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	if len(c.m) >= maxMemEntries {
		for k, e := range c.m {
			if !now.Before(e.expires) {
				delete(c.m, k)
			}
		}
		for k := range c.m {
			if len(c.m) < maxMemEntries {
				break
			}
			delete(c.m, k)
		}
	}
	c.m[key] = memEntry{val: val, expires: now.Add(ttl)}
}

func (c *memCache) SetMany(ctx context.Context, items []cacheItem, ttl time.Duration) {
	for _, it := range items {
		c.Set(ctx, it.key, it.val, ttl)
	}
}
