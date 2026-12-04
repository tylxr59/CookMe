package getme

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeGetme answers like getme 3 with sign-in on and one valid token.
type fakeGetme struct {
	mu        sync.Mutex
	items     []string
	seen      map[string]bool
	batches   int
	failFirst bool
}

func (f *fakeGetme) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fail := func(status int, code, msg string) {
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
	}
	if r.Header.Get("Authorization") != "Bearer getme_good" {
		fail(401, "unauthorized", "Invalid API token")
		return
	}
	switch r.Method + " " + r.URL.Path {
	case "GET /sub/api/me":
		json.NewEncoder(w).Encode(map[string]any{"list": "Groceries", "sign_in_required": true, "user": map[string]any{"username": "alice"}})
	case "POST /sub/api/list/operations":
		var body struct {
			Operations []struct{ ID, Type, Name string }
		}
		json.NewDecoder(r.Body).Decode(&body)
		if len(body.Operations) > 100 {
			fail(422, "validation", "Too many operations")
			return
		}
		f.batches++
		for _, op := range body.Operations {
			if !f.seen[op.ID] {
				f.seen[op.ID] = true
				f.items = append(f.items, op.Name)
			}
		}
		if f.failFirst {
			// The batch committed, but the response is lost.
			f.failFirst = false
			fail(502, "server_error", "Bad gateway")
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"revision": 1, "items": []any{}, "results": []any{}})
	default:
		fail(404, "not_found", "Unknown API endpoint")
	}
}

func TestAdd(t *testing.T) {
	fake := &fakeGetme{seen: map[string]bool{}, failFirst: true}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	c := &Client{BaseURL: srv.URL + "/sub", Token: "getme_good"}
	items := make([]string, 250)
	for i := range items {
		items[i] = "item"
	}
	items[3] = "  "
	items[4] = strings.Repeat("é", 200)
	list, err := c.Add(context.Background(), items)
	if err != nil {
		t.Fatal(err)
	}
	if list != "Groceries" {
		t.Errorf("list name %q", list)
	}
	// 249 items in three batches; the retried first batch isn't doubled.
	if len(fake.items) != 249 || fake.batches != 4 {
		t.Fatalf("got %d items in %d requests", len(fake.items), fake.batches)
	}
	for _, name := range fake.items {
		if len(name) > MaxName {
			t.Fatalf("name over getme's limit: %d bytes", len(name))
		}
	}
}

func TestErrorsAreReadable(t *testing.T) {
	srv := httptest.NewServer(&fakeGetme{seen: map[string]bool{}})
	defer srv.Close()
	for name, c := range map[string]*Client{
		"bad token":   {BaseURL: srv.URL + "/sub", Token: "getme_bad"},
		"wrong path":  {BaseURL: srv.URL + "/elsewhere", Token: "getme_good"},
		"unreachable": {BaseURL: "http://127.0.0.1:1", Token: "getme_good"},
		"not set up":  {},
	} {
		_, err := c.Check(context.Background())
		var e *Error
		if !errors.As(err, &e) || e.Message == "" {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := (&Client{BaseURL: srv.URL + "/sub", Token: "getme_good"}).Add(context.Background(), []string{" ", ""}); err == nil {
		t.Error("sent an empty list")
	}
}

func TestNormalizeURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://list.example.com/":          "https://list.example.com",
		"list.example.com:8080":              "http://list.example.com:8080",
		"https://example.com/getme/api/list": "https://example.com/getme",
		"https://example.com/getme/api":      "https://example.com/getme",
		"https://user:pw@example.com/?x=1#y": "https://example.com",
		"":                                   "",
	} {
		if got, err := NormalizeURL(in); err != nil || got != want {
			t.Errorf("NormalizeURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"ftp://example.com", "http://"} {
		if _, err := NormalizeURL(bad); err == nil {
			t.Errorf("NormalizeURL(%q) accepted", bad)
		}
	}
}
