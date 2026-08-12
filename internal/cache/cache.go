package cache

import (
	"sync"
	"time"

	httpx "github.com/Akkeshri/http-server/internal/http"
)

type Entry struct {
	Key       string
	Status    int
	Headers   map[string]string
	Body      []byte
	CreatedAt time.Time
	ExpiresAt time.Time
	Hits      int64
}

type Cache struct {
	mu         sync.RWMutex
	entries    map[string]*Entry
	maxEntries int
	hits       int64
	misses     int64
}

func New(maxEntries int) *Cache {
	if maxEntries <= 0 {
		maxEntries = 1024
	}
	return &Cache{
		entries:    make(map[string]*Entry),
		maxEntries: maxEntries,
	}
}

func (c *Cache) Key(method, path string) string {
	return method + ":" + path
}

func (c *Cache) Get(key string) (*httpx.Response, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()

	entry, ok := c.entries[key]
	if !ok {
		c.misses++
		return nil, false
	}
	if time.Now().After(entry.ExpiresAt) {
		delete(c.entries, key)
		c.misses++
		return nil, false
	}
	entry.Hits++
	c.hits++

	headers := make(map[string]string, len(entry.Headers))
	for k, v := range entry.Headers {
		headers[k] = v
	}
	body := make([]byte, len(entry.Body))
	copy(body, entry.Body)

	resp := &httpx.Response{
		Status:  entry.Status,
		Headers: headers,
		Body:    body,
	}
	return resp, true
}

func (c *Cache) Set(key string, resp *httpx.Response, ttl time.Duration) {
	if resp == nil || ttl <= 0 {
		return
	}
	if resp.Status < 200 || resp.Status >= 300 {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	if len(c.entries) >= c.maxEntries {
		c.evictOldest()
	}

	headers := make(map[string]string, len(resp.Headers))
	for k, v := range resp.Headers {
		if k == "Date" || k == "X-Request-Id" {
			continue
		}
		headers[k] = v
	}
	body := make([]byte, len(resp.Body))
	copy(body, resp.Body)

	now := time.Now()
	c.entries[key] = &Entry{
		Key:       key,
		Status:    resp.Status,
		Headers:   headers,
		Body:      body,
		CreatedAt: now,
		ExpiresAt: now.Add(ttl),
	}
}

func (c *Cache) evictOldest() {
	var oldestKey string
	var oldest time.Time
	first := true
	for k, e := range c.entries {
		if first || e.CreatedAt.Before(oldest) {
			oldest = e.CreatedAt
			oldestKey = k
			first = false
		}
	}
	if oldestKey != "" {
		delete(c.entries, oldestKey)
	}
}

func (c *Cache) Stats() (hits, misses int64, entries int) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hits, c.misses, len(c.entries)
}

func (c *Cache) Entries() []Entry {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]Entry, 0, len(c.entries))
	for _, e := range c.entries {
		out = append(out, *e)
	}
	return out
}

func (c *Cache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = make(map[string]*Entry)
}
