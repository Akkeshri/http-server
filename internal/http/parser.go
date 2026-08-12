package http

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"
)

var (
	ErrMalformedRequest = errors.New("malformed HTTP request")
	ErrHeaderTooLarge   = errors.New("request header too large")
	ErrBodyTooLarge     = errors.New("request body too large")
	ErrUnsupportedHTTP  = errors.New("unsupported HTTP version")
)

type ParserConfig struct {
	MaxHeaderBytes int
	MaxBodyBytes   int64
}

type ParseError struct {
	Reason string
	Err    error
}

func (e *ParseError) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Reason, e.Err)
	}
	return e.Reason
}

func (e *ParseError) Unwrap() error { return e.Err }

func ParseRequest(r io.Reader, remoteAddr string, cfg ParserConfig) (*Request, error) {
	br := bufio.NewReader(r)

	requestLine, err := readLine(br, cfg.MaxHeaderBytes)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, err
		}
		return nil, &ParseError{Reason: "failed to read request line", Err: err}
	}
	if requestLine == "" {
		return nil, ErrMalformedRequest
	}

	method, path, query, version, err := parseRequestLine(requestLine)
	if err != nil {
		return nil, err
	}
	if version != "HTTP/1.0" && version != "HTTP/1.1" {
		return nil, ErrUnsupportedHTTP
	}

	headers, err := parseHeaders(br, cfg.MaxHeaderBytes)
	if err != nil {
		return nil, err
	}

	body, err := parseBody(br, headers, cfg.MaxBodyBytes)
	if err != nil {
		return nil, err
	}

	return &Request{
		Method:     method,
		Path:       path,
		Query:      query,
		Headers:    headers,
		Body:       body,
		RemoteAddr: remoteAddr,
		StartedAt:  time.Now().UTC(),
		Params:     make(map[string]string),
	}, nil
}

func readLine(br *bufio.Reader, maxBytes int) (string, error) {
	line, err := br.ReadString('\n')
	if err != nil {
		return "", err
	}
	if len(line) > maxBytes {
		return "", ErrHeaderTooLarge
	}
	line = strings.TrimRight(line, "\r\n")
	return line, nil
}

func parseRequestLine(line string) (method, path string, query url.Values, version string, err error) {
	parts := strings.Fields(line)
	if len(parts) != 3 {
		return "", "", nil, "", ErrMalformedRequest
	}
	method = strings.ToUpper(parts[0])
	target := parts[1]
	version = parts[2]

	if method == "" || target == "" {
		return "", "", nil, "", ErrMalformedRequest
	}

	pathPart := target
	query = make(url.Values)
	if idx := strings.IndexByte(target, '?'); idx >= 0 {
		pathPart = target[:idx]
		rawQuery := target[idx+1:]
		query, err = url.ParseQuery(rawQuery)
		if err != nil {
			return "", "", nil, "", &ParseError{Reason: "invalid query string", Err: err}
		}
	}

	if !strings.HasPrefix(pathPart, "/") {
		return "", "", nil, "", ErrMalformedRequest
	}

	return method, pathPart, query, version, nil
}

func parseHeaders(br *bufio.Reader, maxHeaderBytes int) (map[string]string, error) {
	headers := make(map[string]string)
	total := 0

	for {
		line, err := readLine(br, maxHeaderBytes)
		if err != nil {
			return nil, &ParseError{Reason: "failed to read headers", Err: err}
		}
		total += len(line)
		if total > maxHeaderBytes {
			return nil, ErrHeaderTooLarge
		}
		if line == "" {
			break
		}

		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			return nil, ErrMalformedRequest
		}
		name := strings.TrimSpace(line[:colon])
		value := strings.TrimSpace(line[colon+1:])
		if name == "" {
			return nil, ErrMalformedRequest
		}
		canonical := canonicalHeader(name)
		if existing, ok := headers[canonical]; ok {
			headers[canonical] = existing + ", " + value
		} else {
			headers[canonical] = value
		}
	}
	return headers, nil
}

func parseBody(br *bufio.Reader, headers map[string]string, maxBodyBytes int64) ([]byte, error) {
	contentLength := int64(0)
	if cl, ok := headers["Content-Length"]; ok {
		n, err := strconv.ParseInt(strings.TrimSpace(cl), 10, 64)
		if err != nil || n < 0 {
			return nil, ErrMalformedRequest
		}
		contentLength = n
	}

	if contentLength > maxBodyBytes {
		return nil, ErrBodyTooLarge
	}

	if contentLength == 0 {
		if te, ok := headers["Transfer-Encoding"]; ok && strings.EqualFold(te, "chunked") {
			return nil, ErrMalformedRequest
		}
		return nil, nil
	}

	body := make([]byte, contentLength)
	if _, err := io.ReadFull(br, body); err != nil {
		return nil, &ParseError{Reason: "failed to read body", Err: err}
	}
	return body, nil
}

func canonicalHeader(name string) string {
	name = strings.ToLower(name)
	parts := strings.Split(name, "-")
	for i, p := range parts {
		if len(p) == 0 {
			continue
		}
		parts[i] = strings.ToUpper(p[:1]) + strings.ToLower(p[1:])
	}
	return strings.Join(parts, "-")
}

func WriteResponse(w io.Writer, req *Request, resp *Response) error {
	if resp.Headers == nil {
		resp.Headers = make(map[string]string)
	}

	if _, ok := resp.Headers["Content-Type"]; !ok && len(resp.Body) > 0 {
		resp.Headers["Content-Type"] = "text/plain; charset=utf-8"
	}
	if _, ok := resp.Headers["Content-Length"]; !ok {
		resp.Headers["Content-Length"] = strconv.Itoa(len(resp.Body))
	}
	if _, ok := resp.Headers["Date"]; !ok {
		resp.Headers["Date"] = time.Now().UTC().Format(time.RFC1123)
	}
	if req != nil && req.ID != "" {
		if _, ok := resp.Headers["X-Request-Id"]; !ok {
			resp.Headers["X-Request-Id"] = req.ID
		}
	}

	closeConn := resp.CloseConnection
	if req != nil {
		if conn := req.Header("Connection"); strings.EqualFold(conn, "close") {
			closeConn = true
		}
		if closeConn {
			resp.Headers["Connection"] = "close"
		} else {
			resp.Headers["Connection"] = "keep-alive"
		}
	}

	var buf bytes.Buffer
	statusText := StatusText(resp.Status)
	fmt.Fprintf(&buf, "HTTP/1.1 %d %s\r\n", resp.Status, statusText)
	for k, v := range resp.Headers {
		fmt.Fprintf(&buf, "%s: %s\r\n", k, v)
	}
	buf.WriteString("\r\n")
	buf.Write(resp.Body)

	_, err := w.Write(buf.Bytes())
	return err
}

func StatusText(code int) string {
	texts := map[int]string{
		200: "OK",
		201: "Created",
		204: "No Content",
		400: "Bad Request",
		401: "Unauthorized",
		403: "Forbidden",
		404: "Not Found",
		405: "Method Not Allowed",
		408: "Request Timeout",
		413: "Payload Too Large",
		429: "Too Many Requests",
		431: "Request Header Fields Too Large",
		500: "Internal Server Error",
		504: "Gateway Timeout",
	}
	if t, ok := texts[code]; ok {
		return t
	}
	return "Unknown"
}

func ErrorResponse(status int, message string) *Response {
	resp := NewResponse(status, []byte(message))
	resp.SetHeader("Content-Type", "text/plain; charset=utf-8")
	return resp
}
