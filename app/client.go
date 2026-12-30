package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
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
	sent := body.Bytes()
	q, err := http.NewRequestWithContext(ctx, method, path, &body)
	if err != nil {
		return nil, err
	}
	old := place.mark(q, path, sent)
	w := &reply{head: http.Header{}, code: 200}
	h.ServeHTTP(w, q)
	if old && w.head.Get("X-Moved") != "" {
		place.lost()
	}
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

// place is the novel on screen, and how often its chapters had got new numbers
// when it was loaded. The engine refuses requests that still use old numbers.
var place placed

type placed struct {
	mu   sync.Mutex
	id   string
	n    int
	lost func()
}

func (p *placed) set(id string, n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.id, p.n = id, n
}

// moved is for a change that this app made itself: it knows the new numbers.
func (p *placed) moved(id string, n int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.id == id {
		p.n = n
	}
}

func (p *placed) mark(q *http.Request, path string, body []byte) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.id == "" || p.lost == nil || !strings.HasPrefix(path, "/api/") {
		return false
	}
	for _, x := range []string{"open", "update", "web", "library"} {
		if r, ok := strings.CutPrefix(path, "/api/"+x); ok && (r == "" || r[0] == '/' || r[0] == '?') {
			return false
		}
	}
	if !strings.Contains(path, "b="+p.id) && !bytes.Contains(body, []byte(`"b":"`+p.id+`"`)) {
		return false
	}
	q.Header.Set("X-Place", p.id+":"+strconv.Itoa(p.n))
	return true
}

type obj = map[string]any
type none struct{}
