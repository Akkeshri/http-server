package middleware

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/Akkeshri/http-server/internal/cache"
	"github.com/Akkeshri/http-server/internal/http"
	"github.com/Akkeshri/http-server/internal/logger"
	"github.com/Akkeshri/http-server/internal/metrics"
)

func Chain(handler http.Handler, mws ...http.Middleware) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		handler = mws[i](handler)
	}
	return handler
}

func RequestID(next http.Handler) http.Handler {
	return func(ctx context.Context, req *http.Request) (*http.Response, error) {
		id := req.Header("X-Request-Id")
		if id == "" {
			id = generateRequestID()
		}
		req.ID = id
		resp, err := next(ctx, req)
		if resp != nil && resp.Headers != nil {
			resp.SetHeader("X-Request-Id", id)
		}
		return resp, err
	}
}

func generateRequestID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "req-" + hex.EncodeToString(b[:])
}

func Logging(log *logger.Logger) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(ctx context.Context, req *http.Request) (*http.Response, error) {
			start := time.Now()
			resp, err := next(ctx, req)
			status := 500
			if resp != nil {
				status = resp.Status
			}
			cacheStatus := ""
			if v := ctx.Value(cacheResultKey); v != nil {
				cacheStatus = v.(string)
			}
			log.RequestCompleted(req.ID, req.Method, req.Path, req.RemoteAddr, status, time.Since(start).Milliseconds(), cacheStatus)
			return resp, err
		}
	}
}

func Recovery(log *logger.Logger) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(ctx context.Context, req *http.Request) (resp *http.Response, err error) {
			defer func() {
				if r := recover(); r != nil {
					log.Error("handler_panic", logger.Fields{
						"requestId": req.ID,
						"method":    req.Method,
						"path":      req.Path,
						"panic":     fmt.Sprint(r),
					})
					resp = http.ErrorResponse(500, "Internal Server Error")
					err = nil
				}
			}()
			return next(ctx, req)
		}
	}
}

type rateLimiter struct {
	mu       sync.Mutex
	tokens   float64
	max      float64
	refill   float64
	lastTick time.Time
}

func RateLimit(rps int) http.Middleware {
	rl := &rateLimiter{
		tokens:   float64(rps),
		max:      float64(rps),
		refill:   float64(rps),
		lastTick: time.Now(),
	}
	return func(next http.Handler) http.Handler {
		return func(ctx context.Context, req *http.Request) (*http.Response, error) {
			if !rl.allow() {
				return http.ErrorResponse(429, "Too Many Requests"), nil
			}
			return next(ctx, req)
		}
	}
}

func (rl *rateLimiter) allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	now := time.Now()
	elapsed := now.Sub(rl.lastTick).Seconds()
	rl.tokens += elapsed * rl.refill
	if rl.tokens > rl.max {
		rl.tokens = rl.max
	}
	rl.lastTick = now
	if rl.tokens < 1 {
		return false
	}
	rl.tokens--
	return true
}

type AuthConfig struct {
	ProtectedPrefixes []string
	APIKey            string
}

func Auth(cfg AuthConfig) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(ctx context.Context, req *http.Request) (*http.Response, error) {
			if !requiresAuth(req.Path, cfg.ProtectedPrefixes) {
				return next(ctx, req)
			}
			key := req.Header("X-API-Key")
			if key == "" {
				auth := req.Header("Authorization")
				if len(auth) > 7 && auth[:7] == "Bearer " {
					key = auth[7:]
				}
			}
			if cfg.APIKey == "" || key != cfg.APIKey {
				return http.ErrorResponse(401, "Unauthorized"), nil
			}
			return next(ctx, req)
		}
	}
}

func requiresAuth(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if len(path) >= len(p) && path[:len(p)] == p {
			return true
		}
	}
	return false
}

type cacheResultKeyType struct{}

var cacheResultKey = cacheResultKeyType{}

func CacheLookup(c *cache.Cache, collector *metrics.Collector, isCacheable func(*http.Request) bool) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(ctx context.Context, req *http.Request) (*http.Response, error) {
			if req.Method != "GET" || !isCacheable(req) {
				return next(ctx, req)
			}
			key := c.Key(req.Method, req.Path)
			if resp, ok := c.Get(key); ok {
				collector.RecordCacheHit()
				ctx = context.WithValue(ctx, cacheResultKey, "hit")
				return resp, nil
			}
			collector.RecordCacheMiss()
			ctx = context.WithValue(ctx, cacheResultKey, "miss")
			resp, err := next(ctx, req)
			if err != nil || resp == nil {
				return resp, err
			}
			if resp.Status >= 200 && resp.Status < 300 {
				c.Set(key, resp, 0)
			}
			return resp, err
		}
	}
}

func Metrics(collector *metrics.Collector) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(ctx context.Context, req *http.Request) (*http.Response, error) {
			start := time.Now()
			resp, err := next(ctx, req)
			status := 500
			if resp != nil {
				status = resp.Status
			}
			collector.RecordRequest(req.Method, req.Path, status, time.Since(start).Milliseconds())
			return resp, err
		}
	}
}

type handlerPanic struct {
	value any
}

func HandlerTimeout(timeout time.Duration) http.Middleware {
	return func(next http.Handler) http.Handler {
		return func(ctx context.Context, req *http.Request) (*http.Response, error) {
			ctx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()

			type result struct {
				resp  *http.Response
				err   error
				panic *handlerPanic
			}
			ch := make(chan result, 1)
			go func() {
				defer func() {
					if r := recover(); r != nil {
						ch <- result{panic: &handlerPanic{value: r}}
					}
				}()
				resp, err := next(ctx, req)
				ch <- result{resp: resp, err: err}
			}()

			select {
			case <-ctx.Done():
				return http.ErrorResponse(504, "Gateway Timeout"), nil
			case r := <-ch:
				if r.panic != nil {
					panic(r.panic.value)
				}
				return r.resp, r.err
			}
		}
	}
}
