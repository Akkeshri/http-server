package router

import (
	"context"
	"fmt"
	"strings"
	"sync"

	httpx "github.com/Akkeshri/http-server/internal/http"
)

type CachePolicy struct {
	Enabled bool
	TTL     int64
}

type Route struct {
	Method      string
	Pattern     string
	Handler     httpx.Handler
	HandlerName string
	Middleware  []httpx.Middleware
	CachePolicy *CachePolicy
	segments    []segment
}

type segment struct {
	literal string
	param   string
}

type matchResult struct {
	route  *Route
	params map[string]string
}

type Router struct {
	mu     sync.RWMutex
	routes []*Route
}

func New() *Router {
	return &Router{}
}

func (r *Router) Add(method, pattern string, handler httpx.Handler, opts ...RouteOption) {
	route := &Route{
		Method:      strings.ToUpper(method),
		Pattern:     pattern,
		Handler:     handler,
		HandlerName: fmt.Sprintf("%s %s", strings.ToUpper(method), pattern),
		segments:    compileSegments(pattern),
	}
	for _, opt := range opts {
		opt(route)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	r.routes = append(r.routes, route)
}

type RouteOption func(*Route)

func WithHandlerName(name string) RouteOption {
	return func(r *Route) { r.HandlerName = name }
}

func WithMiddleware(mw ...httpx.Middleware) RouteOption {
	return func(r *Route) { r.Middleware = append(r.Middleware, mw...) }
}

func WithCachePolicy(enabled bool, ttlSeconds int64) RouteOption {
	return func(r *Route) {
		r.CachePolicy = &CachePolicy{Enabled: enabled, TTL: ttlSeconds}
	}
}

type MatchResult struct {
	Route          *Route
	Params         map[string]string
	PathExists     bool
	AllowedMethods []string
}

func (r *Router) Match(method, path string) MatchResult {
	r.mu.RLock()
	defer r.mu.RUnlock()

	method = strings.ToUpper(method)
	var allowed []string
	var best *matchResult

	for _, route := range r.routes {
		if route.Pattern == path && route.Method != method {
			allowed = appendUnique(allowed, route.Method)
		}
		m, ok := matchRoute(route, method, path)
		if ok {
			if best == nil {
				best = m
			}
		}
		if route.Pattern == path || matchPathExists(route, path) {
			if route.Method == method {

			} else {
				allowed = appendUnique(allowed, route.Method)
			}
		}
	}

	if best != nil {
		return MatchResult{
			Route:  best.route,
			Params: best.params,
		}
	}

	pathExists := len(allowed) > 0
	if !pathExists {
		for _, route := range r.routes {
			if matchPathExists(route, path) {
				pathExists = true
				if route.Method != method {
					allowed = appendUnique(allowed, route.Method)
				}
			}
		}
	}

	return MatchResult{
		PathExists:     pathExists,
		AllowedMethods: allowed,
	}
}

func (r *Router) Routes() []*Route {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Route, len(r.routes))
	copy(out, r.routes)
	return out
}

func compileSegments(pattern string) []segment {
	parts := strings.Split(strings.Trim(pattern, "/"), "/")
	var segments []segment
	if pattern == "/" {
		return segments
	}
	for _, p := range parts {
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, ":") {
			segments = append(segments, segment{param: strings.TrimPrefix(p, ":")})
		} else {
			segments = append(segments, segment{literal: p})
		}
	}
	return segments
}

func matchRoute(route *Route, method, path string) (*matchResult, bool) {
	if route.Method != method {
		return nil, false
	}
	params, ok := matchSegments(route.segments, path)
	if !ok {
		return nil, false
	}
	return &matchResult{route: route, params: params}, true
}

func matchPathExists(route *Route, path string) bool {
	_, ok := matchSegments(route.segments, path)
	return ok
}

func matchSegments(segments []segment, path string) (map[string]string, bool) {
	trimmed := strings.Trim(path, "/")
	pathParts := []string{}
	if trimmed != "" {
		pathParts = strings.Split(trimmed, "/")
	}

	if len(segments) == 0 {
		if path == "/" || path == "" {
			return map[string]string{}, true
		}
		return nil, false
	}

	if len(pathParts) != len(segments) {
		return nil, false
	}

	params := make(map[string]string)
	for i, seg := range segments {
		part := pathParts[i]
		if seg.param != "" {
			if part == "" {
				return nil, false
			}
			params[seg.param] = part
			continue
		}
		if seg.literal != part {
			return nil, false
		}
	}
	return params, true
}

func appendUnique(list []string, value string) []string {
	for _, v := range list {
		if v == value {
			return list
		}
	}
	return append(list, value)
}

func NotFoundHandler() httpx.Handler {
	return func(ctx context.Context, req *httpx.Request) (*httpx.Response, error) {
		return httpx.ErrorResponse(404, "Not Found"), nil
	}
}

func MethodNotAllowedHandler(allowed []string) httpx.Handler {
	return func(ctx context.Context, req *httpx.Request) (*httpx.Response, error) {
		resp := httpx.ErrorResponse(405, "Method Not Allowed")
		resp.SetHeader("Allow", strings.Join(allowed, ", "))
		return resp, nil
	}
}
