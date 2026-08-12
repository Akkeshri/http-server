package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Akkeshri/http-server/internal/config"
	httppkg "github.com/Akkeshri/http-server/internal/http"
	"github.com/Akkeshri/http-server/internal/logger"
	"github.com/Akkeshri/http-server/internal/metrics"
)

type Server struct {
	cfg        *config.Config
	log        *logger.Logger
	handler    httppkg.Handler
	metrics    *metrics.Collector
	listener   net.Listener
	wg         sync.WaitGroup
	shutdown   chan struct{}
	closed     atomic.Bool
	activeConn atomic.Int64
	totalReqs  atomic.Int64
	totalErrs  atomic.Int64
}

func New(cfg *config.Config, log *logger.Logger, handler httppkg.Handler, m *metrics.Collector) *Server {
	return &Server{
		cfg:      cfg,
		log:      log,
		handler:  handler,
		metrics:  m,
		shutdown: make(chan struct{}),
	}
}

func (s *Server) SetHandler(handler httppkg.Handler) {
	s.handler = handler
}

func (s *Server) Start() error {
	ln, err := net.Listen("tcp", s.cfg.Address())
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	s.listener = ln
	s.log.Info("server_started", logger.Fields{
		"address":    s.cfg.Address(),
		"staticRoot": s.cfg.StaticRoot,
	})

	go s.acceptLoop()
	return nil
}

func (s *Server) acceptLoop() {
	for {
		if s.closed.Load() {
			return
		}

		if err := s.listener.(*net.TCPListener).SetDeadline(time.Now().Add(500 * time.Millisecond)); err != nil {
			if s.closed.Load() {
				return
			}
		}

		conn, err := s.listener.Accept()
		if err != nil {
			if s.closed.Load() {
				return
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				select {
				case <-s.shutdown:
					return
				default:
					continue
				}
			}
			s.log.Error("accept_failed", logger.Fields{"error": err.Error()})
			continue
		}

		if int(s.activeConn.Load()) >= s.cfg.MaxConnections {
			conn.Close()
			s.log.Warn("connection_rejected", logger.Fields{"reason": "max_connections"})
			continue
		}

		s.wg.Add(1)
		go s.handleConn(conn)
	}
}

func (s *Server) handleConn(conn net.Conn) {
	defer s.wg.Done()
	defer conn.Close()

	s.activeConn.Add(1)
	s.metrics.IncActiveConnections()
	defer func() {
		s.activeConn.Add(-1)
		s.metrics.DecActiveConnections()
	}()

	remoteAddr := conn.RemoteAddr().String()
	keepAlive := true

	for keepAlive && !s.closed.Load() {
		if s.cfg.IdleTimeout > 0 {
			_ = conn.SetDeadline(time.Now().Add(s.cfg.IdleTimeout))
		}

		if s.cfg.ReadTimeout > 0 {
			_ = conn.SetReadDeadline(time.Now().Add(s.cfg.ReadTimeout))
		}

		req, err := httppkg.ParseRequest(conn, remoteAddr, httppkg.ParserConfig{
			MaxHeaderBytes: s.cfg.MaxHeaderBytes,
			MaxBodyBytes:   s.cfg.MaxBodyBytes,
		})
		if err != nil {
			if errors.Is(err, io.EOF) {
				return
			}
			s.writeError(conn, nil, mapParseError(err))
			s.totalErrs.Add(1)
			return
		}

		s.totalReqs.Add(1)
		ctx := context.Background()
		resp, err := s.handler(ctx, req)
		if err != nil {
			resp = httppkg.ErrorResponse(500, "Internal Server Error")
			s.totalErrs.Add(1)
		}

		if s.cfg.WriteTimeout > 0 {
			_ = conn.SetWriteDeadline(time.Now().Add(s.cfg.WriteTimeout))
		}

		if resp == nil {
			resp = httppkg.ErrorResponse(500, "Internal Server Error")
		}

		connHeader := req.Header("Connection")
		if s.closed.Load() || resp.CloseConnection || connHeader == "close" {
			resp.CloseConnection = true
			keepAlive = false
		}

		if err := httppkg.WriteResponse(conn, req, resp); err != nil {
			s.totalErrs.Add(1)
			return
		}

		if resp.Status >= 400 {
			s.totalErrs.Add(1)
		}
	}
}

func mapParseError(err error) *httppkg.Response {
	switch {
	case errors.Is(err, httppkg.ErrMalformedRequest),
		errors.Is(err, httppkg.ErrUnsupportedHTTP):
		return httppkg.ErrorResponse(400, "Bad Request")
	case errors.Is(err, httppkg.ErrHeaderTooLarge):
		return httppkg.ErrorResponse(431, "Request Header Fields Too Large")
	case errors.Is(err, httppkg.ErrBodyTooLarge):
		return httppkg.ErrorResponse(413, "Payload Too Large")
	default:
		var pe *httppkg.ParseError
		if errors.As(err, &pe) {
			return httppkg.ErrorResponse(400, "Bad Request")
		}
		return httppkg.ErrorResponse(408, "Request Timeout")
	}
}

func (s *Server) writeError(conn net.Conn, req *httppkg.Request, resp *httppkg.Response) {
	resp.CloseConnection = true
	_ = httppkg.WriteResponse(conn, req, resp)
}

func (s *Server) Shutdown(ctx context.Context) error {
	if s.closed.Swap(true) {
		return nil
	}
	close(s.shutdown)

	if s.listener != nil {
		_ = s.listener.Close()
	}

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (s *Server) ActiveConnections() int64 {
	return s.activeConn.Load()
}

func (s *Server) Stats() (requests int64, errors int64) {
	return s.totalReqs.Load(), s.totalErrs.Load()
}
