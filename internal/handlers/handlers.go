package handlers

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Akkeshri/http-server/internal/cache"
	"github.com/Akkeshri/http-server/internal/http"
	"github.com/Akkeshri/http-server/internal/metrics"
	"github.com/Akkeshri/http-server/internal/router"
	"github.com/Akkeshri/http-server/internal/server"
)

func Health(ctx context.Context, req *http.Request) (*http.Response, error) {
	resp := http.NewResponse(200, []byte(`{"status":"ok"}`))
	resp.SetHeader("Content-Type", "application/json")
	return resp, nil
}

func Echo(ctx context.Context, req *http.Request) (*http.Response, error) {
	body, err := json.Marshal(map[string]any{
		"method":  req.Method,
		"path":    req.Path,
		"query":   req.Query,
		"headers": req.Headers,
		"body":    string(req.Body),
	})
	if err != nil {
		return http.ErrorResponse(500, "failed to encode echo"), nil
	}
	resp := http.NewResponse(200, body)
	resp.SetHeader("Content-Type", "application/json")
	return resp, nil
}

func UserByID(ctx context.Context, req *http.Request) (*http.Response, error) {
	id := req.Params["id"]
	body, _ := json.Marshal(map[string]string{
		"id":   id,
		"name": fmt.Sprintf("User %s", id),
	})
	resp := http.NewResponse(200, body)
	resp.SetHeader("Content-Type", "application/json")
	return resp, nil
}

func Slow(ctx context.Context, req *http.Request) (*http.Response, error) {
	delay := req.Query.Get("delay")
	d := 2 * time.Second
	if delay != "" {
		if parsed, err := time.ParseDuration(delay); err == nil {
			d = parsed
		}
	}
	select {
	case <-ctx.Done():
		return http.ErrorResponse(504, "Gateway Timeout"), nil
	case <-time.After(d):
	}
	resp := http.NewResponse(200, []byte(`{"slow":true}`))
	resp.SetHeader("Content-Type", "application/json")
	return resp, nil
}

func Panic(ctx context.Context, req *http.Request) (*http.Response, error) {
	panic("intentional panic")
}

func MetricsHandler(collector *metrics.Collector) http.Handler {
	return func(ctx context.Context, req *http.Request) (*http.Response, error) {
		resp := http.NewResponse(200, []byte(collector.RenderPrometheus()))
		resp.SetHeader("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		return resp, nil
	}
}

func DebugRoutes(r *router.Router) http.Handler {
	return func(ctx context.Context, req *http.Request) (*http.Response, error) {
		routes := r.Routes()
		type routeInfo struct {
			Method      string `json:"method"`
			Pattern     string `json:"pattern"`
			HandlerName string `json:"handlerName"`
			Cacheable   bool   `json:"cacheable"`
		}
		out := make([]routeInfo, 0, len(routes))
		for _, rt := range routes {
			out = append(out, routeInfo{
				Method:      rt.Method,
				Pattern:     rt.Pattern,
				HandlerName: rt.HandlerName,
				Cacheable:   rt.CachePolicy != nil && rt.CachePolicy.Enabled,
			})
		}
		body, _ := json.MarshalIndent(map[string]any{"routes": out}, "", "  ")
		resp := http.NewResponse(200, body)
		resp.SetHeader("Content-Type", "application/json")
		return resp, nil
	}
}

func DebugCache(c *cache.Cache) http.Handler {
	return func(ctx context.Context, req *http.Request) (*http.Response, error) {
		hits, misses, count := c.Stats()
		body, _ := json.MarshalIndent(map[string]any{
			"hits":    hits,
			"misses":  misses,
			"entries": count,
			"items":   c.Entries(),
		}, "", "  ")
		resp := http.NewResponse(200, body)
		resp.SetHeader("Content-Type", "application/json")
		return resp, nil
	}
}

func DebugConnections(srv *server.Server) http.Handler {
	return func(ctx context.Context, req *http.Request) (*http.Response, error) {
		body, _ := json.MarshalIndent(map[string]any{
			"activeConnections": srv.ActiveConnections(),
		}, "", "  ")
		resp := http.NewResponse(200, body)
		resp.SetHeader("Content-Type", "application/json")
		return resp, nil
	}
}
