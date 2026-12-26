// Package cache is a small key/value store with TTL and counters. Redis backs it
// in production; an in-memory version is used when no REDIS_URL is configured.
package cache

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

type Store interface {
	Get(ctx context.Context, key string) (string, bool)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Delete(ctx context.Context, keys ...string) error
	// Incr increases a counter that expires ttl after its first increment.
	Incr(ctx context.Context, key string, ttl time.Duration) (int64, error)
	// SetNX stores the key only when it does not exist yet.
	SetNX(ctx context.Context, key string, ttl time.Duration) (bool, error)
	Name() string
	Ping(ctx context.Context) error
}

// Remember returns the cached value or computes and stores it.
func Remember[T any](ctx context.Context, s Store, key string, ttl time.Duration, load func() (T, error)) (T, error) {
	var v T
	if raw, ok := s.Get(ctx, key); ok && json.Unmarshal([]byte(raw), &v) == nil {
		return v, nil
	}
	v, err := load()
	if err != nil {
		return v, err
	}
	if raw, err := json.Marshal(v); err == nil {
		_ = s.Set(ctx, key, string(raw), ttl)
	}
	return v, nil
}

type entry struct {
	value   string
	count   int64
	expires time.Time
}

type Memory struct {
	mu   sync.Mutex
	m    map[string]entry
	next int // size at which expired entries are removed
}

const sweepAt = 10000

func NewMemory() *Memory { return &Memory{m: map[string]entry{}, next: sweepAt} }

func (c *Memory) live(key string) (entry, bool) {
	e, ok := c.m[key]
	if ok && time.Now().After(e.expires) {
		delete(c.m, key)
		return entry{}, false
	}
	return e, ok
}

// sweep removes expired entries. It waits until the map has doubled since the last
// time, so that a flood of keys does not make every call walk through all of them.
func (c *Memory) sweep() {
	if len(c.m) < c.next {
		return
	}
	now := time.Now()
	for k, e := range c.m {
		if now.After(e.expires) {
			delete(c.m, k)
		}
	}
	c.next = max(sweepAt, 2*len(c.m))
}

func (c *Memory) Get(_ context.Context, key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.live(key)
	return e.value, ok
}

func (c *Memory) Set(_ context.Context, key, value string, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep()
	c.m[key] = entry{value: value, expires: time.Now().Add(ttl)}
	return nil
}

func (c *Memory) Delete(_ context.Context, keys ...string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range keys {
		delete(c.m, k)
	}
	return nil
}

func (c *Memory) Incr(_ context.Context, key string, ttl time.Duration) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep()
	e, ok := c.live(key)
	if !ok {
		e = entry{expires: time.Now().Add(ttl)}
	}
	e.count++
	c.m[key] = e
	return e.count, nil
}

func (c *Memory) SetNX(_ context.Context, key string, ttl time.Duration) (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sweep()
	if _, ok := c.live(key); ok {
		return false, nil
	}
	c.m[key] = entry{value: "1", expires: time.Now().Add(ttl)}
	return true, nil
}

func (c *Memory) Name() string               { return "memory" }
func (c *Memory) Ping(context.Context) error { return nil }

type Redis struct{ rdb *redis.Client }

func NewRedis(rdb *redis.Client) *Redis { return &Redis{rdb} }

const prefix = "gotreon:"

func (c *Redis) Get(ctx context.Context, key string) (string, bool) {
	v, err := c.rdb.Get(ctx, prefix+key).Result()
	return v, err == nil
}
func (c *Redis) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return c.rdb.Set(ctx, prefix+key, value, ttl).Err()
}
func (c *Redis) Delete(ctx context.Context, keys ...string) error {
	full := make([]string, len(keys))
	for i, k := range keys {
		full[i] = prefix + k
	}
	return c.rdb.Del(ctx, full...).Err()
}

var incrScript = redis.NewScript(`local n = redis.call('INCR', KEYS[1]); if n == 1 then redis.call('PEXPIRE', KEYS[1], ARGV[1]) end; return n`)

func (c *Redis) Incr(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	return incrScript.Run(ctx, c.rdb, []string{prefix + key}, ttl.Milliseconds()).Int64()
}
func (c *Redis) SetNX(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return c.rdb.SetNX(ctx, prefix+key, "1", ttl).Result()
}
func (c *Redis) Name() string                   { return "redis" }
func (c *Redis) Ping(ctx context.Context) error { return c.rdb.Ping(ctx).Err() }
