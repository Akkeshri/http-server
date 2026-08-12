package config

import (
	"flag"
	"fmt"
	"os"
	"time"
)

type Config struct {
	Host              string
	Port              int
	StaticRoot        string
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	HandlerTimeout    time.Duration
	ShutdownTimeout   time.Duration
	MaxHeaderBytes    int
	MaxBodyBytes      int64
	MaxConnections    int
	RateLimitRPS      int
	Debug             bool
	CacheMaxEntries   int
	CacheDefaultTTL   time.Duration
}

func Default() *Config {
	return &Config{
		Host:              "0.0.0.0",
		Port:              8080,
		StaticRoot:        "./public",
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		IdleTimeout:       30 * time.Second,
		HandlerTimeout:    30 * time.Second,
		ShutdownTimeout:   10 * time.Second,
		MaxHeaderBytes:    8192,
		MaxBodyBytes:      1 << 20,
		MaxConnections:    10000,
		RateLimitRPS:      1000,
		Debug:             false,
		CacheMaxEntries:   1024,
		CacheDefaultTTL:   60 * time.Second,
	}
}

func LoadFromFlags(args []string) (*Config, error) {
	cfg := Default()
	fs := flag.NewFlagSet("server", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)

	host := fs.String("host", cfg.Host, "Host address to bind")
	port := fs.Int("port", cfg.Port, "Port to listen on")
	static := fs.String("static", cfg.StaticRoot, "Static files root directory")
	readTimeout := fs.Duration("read-timeout", cfg.ReadTimeout, "Read timeout per request")
	writeTimeout := fs.Duration("write-timeout", cfg.WriteTimeout, "Write timeout per response")
	idleTimeout := fs.Duration("idle-timeout", cfg.IdleTimeout, "Idle timeout between keep-alive requests")
	handlerTimeout := fs.Duration("handler-timeout", cfg.HandlerTimeout, "Maximum handler execution time")
	shutdownTimeout := fs.Duration("shutdown-timeout", cfg.ShutdownTimeout, "Graceful shutdown drain timeout")
	maxHeader := fs.Int("max-header-bytes", cfg.MaxHeaderBytes, "Maximum request header size")
	maxBody := fs.Int64("max-body-bytes", cfg.MaxBodyBytes, "Maximum request body size")
	maxConns := fs.Int("max-connections", cfg.MaxConnections, "Maximum concurrent connections")
	rateLimit := fs.Int("rate-limit-rps", cfg.RateLimitRPS, "Global rate limit requests per second")
	debug := fs.Bool("debug", cfg.Debug, "Enable debug routes and verbose logging")
	cacheMax := fs.Int("cache-max-entries", cfg.CacheMaxEntries, "Maximum cache entries")
	cacheTTL := fs.Duration("cache-ttl", cfg.CacheDefaultTTL, "Default cache TTL for cacheable routes")

	if err := fs.Parse(args); err != nil {
		return nil, err
	}

	cfg.Host = *host
	cfg.Port = *port
	cfg.StaticRoot = *static
	cfg.ReadTimeout = *readTimeout
	cfg.WriteTimeout = *writeTimeout
	cfg.IdleTimeout = *idleTimeout
	cfg.HandlerTimeout = *handlerTimeout
	cfg.ShutdownTimeout = *shutdownTimeout
	cfg.MaxHeaderBytes = *maxHeader
	cfg.MaxBodyBytes = *maxBody
	cfg.MaxConnections = *maxConns
	cfg.RateLimitRPS = *rateLimit
	cfg.Debug = *debug
	cfg.CacheMaxEntries = *cacheMax
	cfg.CacheDefaultTTL = *cacheTTL

	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return cfg, nil
}

func (c *Config) Validate() error {
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535, got %d", c.Port)
	}
	if c.ReadTimeout <= 0 || c.WriteTimeout <= 0 || c.IdleTimeout <= 0 {
		return fmt.Errorf("timeouts must be positive")
	}
	if c.HandlerTimeout <= 0 || c.ShutdownTimeout <= 0 {
		return fmt.Errorf("handler and shutdown timeouts must be positive")
	}
	if c.MaxHeaderBytes <= 0 {
		return fmt.Errorf("max header bytes must be positive")
	}
	if c.MaxBodyBytes <= 0 {
		return fmt.Errorf("max body bytes must be positive")
	}
	return nil
}

func (c *Config) Address() string {
	return fmt.Sprintf("%s:%d", c.Host, c.Port)
}
