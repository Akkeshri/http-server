package http

import (
	"context"
	"net/url"
	"time"
)

type Request struct {
	ID         string
	Method     string
	Path       string
	Query      url.Values
	Headers    map[string]string
	Body       []byte
	RemoteAddr string
	StartedAt  time.Time
	Params     map[string]string
}

func (r *Request) Header(name string) string {
	if r.Headers == nil {
		return ""
	}
	return r.Headers[name]
}

type Response struct {
	Status          int
	Headers         map[string]string
	Body            []byte
	CloseConnection bool
}

func NewResponse(status int, body []byte) *Response {
	return &Response{
		Status:  status,
		Body:    body,
		Headers: make(map[string]string),
	}
}

func (r *Response) SetHeader(name, value string) {
	if r.Headers == nil {
		r.Headers = make(map[string]string)
	}
	r.Headers[name] = value
}

type Handler func(ctx context.Context, req *Request) (*Response, error)

type Middleware func(next Handler) Handler

type HandlerFunc Handler

func (f HandlerFunc) Serve(ctx context.Context, req *Request) (*Response, error) {
	return f(ctx, req)
}
