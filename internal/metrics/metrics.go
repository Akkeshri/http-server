package metrics

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

type Collector struct {
	requestsTotal   map[string]*atomic.Int64
	errorsTotal     atomic.Int64
	cacheHits       atomic.Int64
	cacheMisses     atomic.Int64
	activeConns     atomic.Int64
	durationBuckets []int64
	durationCounts  []atomic.Int64
	mu              sync.RWMutex
}

var defaultBuckets = []int64{1, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000}

func New() *Collector {
	c := &Collector{
		requestsTotal:   make(map[string]*atomic.Int64),
		durationBuckets: defaultBuckets,
		durationCounts:  make([]atomic.Int64, len(defaultBuckets)+1),
	}
	return c
}

func (c *Collector) IncActiveConnections() {
	c.activeConns.Add(1)
}

func (c *Collector) DecActiveConnections() {
	c.activeConns.Add(-1)
}

func (c *Collector) ActiveConnections() int64 {
	return c.activeConns.Load()
}

func (c *Collector) RecordRequest(method, path string, status int, durationMs int64) {
	key := fmt.Sprintf(`method=%q,path=%q,status=%q`, method, path, fmt.Sprintf("%d", status))
	c.mu.Lock()
	counter, ok := c.requestsTotal[key]
	if !ok {
		counter = &atomic.Int64{}
		c.requestsTotal[key] = counter
	}
	c.mu.Unlock()
	counter.Add(1)

	if status >= 400 {
		c.errorsTotal.Add(1)
	}

	idx := len(c.durationCounts) - 1
	for i, bound := range c.durationBuckets {
		if durationMs <= bound {
			idx = i
			break
		}
	}
	c.durationCounts[idx].Add(1)
}

func (c *Collector) RecordCacheHit()  { c.cacheHits.Add(1) }
func (c *Collector) RecordCacheMiss() { c.cacheMisses.Add(1) }

func (c *Collector) RenderPrometheus() string {
	var b strings.Builder

	c.mu.RLock()
	keys := make([]string, 0, len(c.requestsTotal))
	for k := range c.requestsTotal {
		keys = append(keys, k)
	}
	c.mu.RUnlock()
	sort.Strings(keys)

	for _, k := range keys {
		c.mu.RLock()
		val := c.requestsTotal[k].Load()
		c.mu.RUnlock()
		fmt.Fprintf(&b, "http_requests_total{%s} %d\n", k, val)
	}

	for i, bound := range c.durationBuckets {
		fmt.Fprintf(&b, "http_request_duration_ms_bucket{le=\"%d\"} %d\n", bound, c.durationCounts[i].Load())
	}
	fmt.Fprintf(&b, "http_request_duration_ms_bucket{le=\"+Inf\"} %d\n", c.durationCounts[len(c.durationBuckets)].Load())

	fmt.Fprintf(&b, "http_errors_total %d\n", c.errorsTotal.Load())
	fmt.Fprintf(&b, "http_active_connections %d\n", c.activeConns.Load())
	fmt.Fprintf(&b, "http_cache_hits_total %d\n", c.cacheHits.Load())
	fmt.Fprintf(&b, "http_cache_misses_total %d\n", c.cacheMisses.Load())

	return b.String()
}

func (c *Collector) Snapshot() map[string]int64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := map[string]int64{
		errorsKey:         c.errorsTotal.Load(),
		activeConnsKey:    c.activeConns.Load(),
		cacheHitsKey:      c.cacheHits.Load(),
		cacheMissesKey:    c.cacheMisses.Load(),
	}
	for k, v := range c.requestsTotal {
		out["requests:"+k] = v.Load()
	}
	return out
}

const (
	errorsKey      = "http_errors_total"
	activeConnsKey = "http_active_connections"
	cacheHitsKey   = "http_cache_hits_total"
	cacheMissesKey = "http_cache_misses_total"
)
