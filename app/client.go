package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
)

// reply collects an answer of the engine, which runs inside this program. No
// network port is involved.
type reply struct {
	head http.Header
	code int
	body bytes.Buffer
}

func (r *reply) Header() http.Header         { return r.head }
func (r *reply) WriteHeader(c int)           { r.code = c }
func (r *reply) Write(b []byte) (int, error) { return r.body.Write(b) }

func ask(ctx context.Context, h http.Handler, method, path string, in any) ([]byte, error) {
	var body bytes.Buffer
	if in != nil {
		if err := json.NewEncoder(&body).Encode(in); err != nil {
			return nil, err
		}
	}
	q, err := http.NewRequestWithContext(ctx, method, path, &body)
	if err != nil {
		return nil, err
	}
	w := &reply{head: http.Header{}, code: 200}
	h.ServeHTTP(w, q)
	if w.code >= 400 {
		var e struct{ Error string }
		if json.Unmarshal(w.body.Bytes(), &e) == nil && e.Error != "" {
			return nil, errors.New(e.Error)
		}
		return nil, errors.New(http.StatusText(w.code))
	}
	return w.body.Bytes(), nil
}

func get[T any](h http.Handler, path string) (v T, err error) {
	b, err := ask(context.Background(), h, "GET", path, nil)
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	return v, err
}

func post[T any](h http.Handler, path string, in any) (v T, err error) {
	if in == nil {
		in = struct{}{}
	}
	b, err := ask(context.Background(), h, "POST", path, in)
	if err == nil {
		err = json.Unmarshal(b, &v)
	}
	return v, err
}

type obj = map[string]any
type none struct{}
