package handlers

import (
	"context"
	"mime"
	"os"
	"path/filepath"
	"strings"

	"github.com/Akkeshri/http-server/internal/http"
)

type StaticFileHandler struct {
	Root        string
	StripPrefix string
}

func NewStaticFileHandler(root string) *StaticFileHandler {
	return &StaticFileHandler{Root: root}
}

func (s *StaticFileHandler) WithStripPrefix(prefix string) *StaticFileHandler {
	s.StripPrefix = prefix
	return s
}

func (s *StaticFileHandler) Serve(ctx context.Context, req *http.Request) (*http.Response, error) {
	if req.Method != "GET" && req.Method != "HEAD" {
		return http.ErrorResponse(405, "Method Not Allowed"), nil
	}

	requestPath := req.Path
	if s.StripPrefix != "" {
		if !strings.HasPrefix(requestPath, s.StripPrefix) {
			return http.ErrorResponse(404, "Not Found"), nil
		}
		requestPath = strings.TrimPrefix(requestPath, s.StripPrefix)
		if requestPath == "" {
			requestPath = "/"
		}
	}

	cleanPath := filepath.Clean(requestPath)
	if !strings.HasPrefix(cleanPath, "/") {
		return http.ErrorResponse(400, "Bad Request"), nil
	}
	rel := strings.TrimPrefix(cleanPath, "/")
	if wildcard, ok := req.Params["*"]; ok && wildcard != "" {
		if strings.Contains(wildcard, "..") {
			return http.ErrorResponse(403, "Forbidden"), nil
		}
		rel = wildcard
	}
	if strings.Contains(rel, "..") {
		return http.ErrorResponse(403, "Forbidden"), nil
	}
	if strings.HasPrefix(rel, "static/") {
		rel = strings.TrimPrefix(rel, "static/")
	}
	if rel == "" {
		rel = "index.html"
	}

	absRoot, err := filepath.Abs(s.Root)
	if err != nil {
		return http.ErrorResponse(500, "Internal Server Error"), nil
	}

	target := filepath.Join(absRoot, rel)
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return http.ErrorResponse(400, "Bad Request"), nil
	}

	if !strings.HasPrefix(absTarget, absRoot+string(os.PathSeparator)) && absTarget != absRoot {
		return http.ErrorResponse(403, "Forbidden"), nil
	}

	info, err := os.Stat(absTarget)
	if err != nil {
		if os.IsNotExist(err) {
			return http.ErrorResponse(404, "Not Found"), nil
		}
		return http.ErrorResponse(500, "Internal Server Error"), nil
	}
	if info.IsDir() {
		index := filepath.Join(absTarget, "index.html")
		info, err = os.Stat(index)
		if err != nil {
			return http.ErrorResponse(403, "Forbidden"), nil
		}
		absTarget = index
	}

	data, err := os.ReadFile(absTarget)
	if err != nil {
		return http.ErrorResponse(500, "Internal Server Error"), nil
	}

	body := data
	if req.Method == "HEAD" {
		body = nil
	}

	resp := http.NewResponse(200, body)
	contentType := mime.TypeByExtension(filepath.Ext(absTarget))
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	resp.SetHeader("Content-Type", contentType)
	return resp, nil
}
