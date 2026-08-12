package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/Akkeshri/http-server/internal/cache"
	"github.com/Akkeshri/http-server/internal/config"
	"github.com/Akkeshri/http-server/internal/handlers"
	httppkg "github.com/Akkeshri/http-server/internal/http"
	"github.com/Akkeshri/http-server/internal/logger"
	"github.com/Akkeshri/http-server/internal/metrics"
	"github.com/Akkeshri/http-server/internal/middleware"
	"github.com/Akkeshri/http-server/internal/router"
	"github.com/Akkeshri/http-server/internal/server"
)

func main() {
	cfg, err := config.LoadFromFlags(os.Args[1:])
	if err != nil {
		fmt.Fprintf(os.Stderr, "config error: %v\n", err)
		os.Exit(1)
	}

	log := logger.New(cfg.Debug)
	collector := metrics.New()
	c := cache.New(cfg.CacheMaxEntries)
	r := router.New()
	static := handlers.NewStaticFileHandler(cfg.StaticRoot)

	registerRoutes(r, static, collector, c, cfg)

	srv := server.New(cfg, log, nil, collector)
	if cfg.Debug {
		r.Add("GET", "/debug/connections", handlers.DebugConnections(srv), router.WithHandlerName("debugConnections"))
	}
	rootHandler := buildHandlerChain(r, log, collector, c, cfg)
	srv.SetHandler(rootHandler)
	if err := srv.Start(); err != nil {
		log.Error("server_start_failed", logger.Fields{"error": err.Error()})
		os.Exit(1)
	}

	printStartupBanner(cfg)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	fmt.Fprintf(os.Stderr, "Shutdown requested. Draining active requests for up to %s...\n", cfg.ShutdownTimeout)
	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		log.Warn("shutdown_timeout", logger.Fields{"error": err.Error()})
	}

	reqs, errs := srv.Stats()
	fmt.Fprintf(os.Stderr, "Shutdown complete. Requests served: %d, errors: %d\n", reqs, errs)
}

func registerRoutes(r *router.Router, static *handlers.StaticFileHandler, collector *metrics.Collector, c *cache.Cache, cfg *config.Config) {
	cacheTTL := int64(cfg.CacheDefaultTTL.Seconds())
	r.Add("GET", "/health", handlers.Health, router.WithHandlerName("health"), router.WithCachePolicy(true, cacheTTL))
	r.Add("GET", "/echo", handlers.Echo, router.WithHandlerName("echo"))
	r.Add("POST", "/echo", handlers.Echo, router.WithHandlerName("echo"))
	r.Add("GET", "/users/:id", handlers.UserByID, router.WithHandlerName("userById"), router.WithCachePolicy(true, cacheTTL))
	r.Add("GET", "/slow", handlers.Slow, router.WithHandlerName("slow"))
	r.Add("GET", "/panic", handlers.Panic, router.WithHandlerName("panic"))
	r.Add("GET", "/metrics", handlers.MetricsHandler(collector), router.WithHandlerName("metrics"))
	r.Add("GET", "/static/*", static.Serve, router.WithHandlerName("static"), router.WithCachePolicy(true, cacheTTL))

	if cfg.Debug {
		r.Add("GET", "/debug/routes", handlers.DebugRoutes(r), router.WithHandlerName("debugRoutes"))
		r.Add("GET", "/debug/cache", handlers.DebugCache(c), router.WithHandlerName("debugCache"))
	}
}

func buildHandlerChain(r *router.Router, log *logger.Logger, collector *metrics.Collector, c *cache.Cache, cfg *config.Config) httppkg.Handler {
	dispatch := func(ctx context.Context, req *httppkg.Request) (*httppkg.Response, error) {
		match := r.Match(req.Method, req.Path)
		if match.Route == nil {
			if match.PathExists {
				return router.MethodNotAllowedHandler(match.AllowedMethods)(ctx, req)
			}
			return router.NotFoundHandler()(ctx, req)
		}
		for k, v := range match.Params {
			req.Params[k] = v
		}
		return match.Route.Handler(ctx, req)
	}

	isCacheable := func(req *httppkg.Request) bool {
		match := r.Match(req.Method, req.Path)
		if match.Route == nil || match.Route.CachePolicy == nil {
			return false
		}
		return match.Route.CachePolicy.Enabled
	}

	return middleware.Chain(dispatch,
		middleware.RequestID,
		middleware.Logging(log),
		middleware.Recovery(log),
		middleware.RateLimit(cfg.RateLimitRPS),
		middleware.Auth(middleware.AuthConfig{
			ProtectedPrefixes: []string{"/admin"},
			APIKey:            os.Getenv("HTTP_SERVER_API_KEY"),
		}),
		middleware.CacheLookup(c, collector, isCacheable),
		middleware.HandlerTimeout(cfg.HandlerTimeout),
		middleware.Metrics(collector),
	)
}

func printStartupBanner(cfg *config.Config) {
	fmt.Fprintf(os.Stderr, "HTTP server listening on :%d\n", cfg.Port)
	fmt.Fprintf(os.Stderr, "Static root: %s\n", cfg.StaticRoot)
	fmt.Fprintf(os.Stderr, "Read timeout: %s\n", cfg.ReadTimeout)
	fmt.Fprintf(os.Stderr, "Metrics: http://localhost:%d/metrics\n", cfg.Port)
	if cfg.Debug {
		fmt.Fprintf(os.Stderr, "Debug routes enabled\n")
	}
}
