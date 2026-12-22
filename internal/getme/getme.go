// Package getme sends ingredients to a getme 3 shopping list
// (https://github.com/tylxr59/getme) through its JSON API.
package getme

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tylxr59/cookme/internal/netmsg"
)

// MaxName is getme's limit on an item name, in bytes.
const MaxName = 160

// batchSize is getme's limit on operations per request.
const batchSize = 100

// Client talks to one getme server. Token is an API token
// ("getme_..."), needed when the getme list has sign-in turned on.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
}

// Error is a failure worth showing to people as is.
type Error struct{ Message string }

func (e *Error) Error() string { return e.Message }

// NormalizeURL checks a getme address and trims it to its base, so
// "https://list.example.com/getme/" and ".../getme/api/list" both work.
func NormalizeURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", &Error{"Enter getme's address, like https://list.example.com."}
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	p := strings.TrimRight(u.Path, "/")
	if i := strings.Index(p, "/api/"); i >= 0 || strings.HasSuffix(p, "/api") {
		if i < 0 {
			i = len(p) - len("/api")
		}
		p = p[:i]
	}
	u.Path = p
	return strings.TrimRight(u.String(), "/"), nil
}

// Info is what getme says about the list and the token's owner.
type Info struct {
	List           string `json:"list"`
	SignInRequired bool   `json:"sign_in_required"`
	User           *struct {
		Username string `json:"username"`
	} `json:"user"`
}

// Check confirms getme is reachable and the token works.
func (c *Client) Check(ctx context.Context) (Info, error) {
	var info Info
	if err := c.do(ctx, http.MethodGet, "/api/me", nil, &info); err != nil {
		return info, err
	}
	if info.SignInRequired && info.User == nil {
		return info, &Error{"getme needs an API token. Create one in getme under Settings → API tokens."}
	}
	return info, nil
}

// Add appends items to the list and returns the list's name. Items are sent
// in batches with operation IDs, and a batch is retried once with the same
// IDs, so a dropped response never adds an item twice.
func (c *Client) Add(ctx context.Context, items []string) (string, error) {
	prefix := make([]byte, 8)
	rand.Read(prefix)
	runID := "cookme-" + hex.EncodeToString(prefix)
	type op struct {
		ID   string `json:"id"`
		Type string `json:"type"`
		Name string `json:"name"`
	}
	var ops []op
	for _, item := range items {
		name := Truncate(strings.Join(strings.Fields(item), " "))
		if name == "" {
			continue
		}
		ops = append(ops, op{ID: fmt.Sprintf("%s:%d", runID, len(ops)), Type: "add", Name: name})
	}
	if len(ops) == 0 {
		return "", &Error{"Choose at least one item to add."}
	}
	// Checking first gives a clear message for a bad token and tells us
	// the list's name, which the operations response leaves out.
	info, err := c.Check(ctx)
	if err != nil {
		return "", err
	}
	for start := 0; start < len(ops); start += batchSize {
		batch := ops[start:min(start+batchSize, len(ops))]
		body := map[string]any{"operations": batch}
		err := c.do(ctx, http.MethodPost, "/api/list/operations", body, nil)
		var retry *retryable
		if errors.As(err, &retry) {
			err = c.do(ctx, http.MethodPost, "/api/list/operations", body, nil)
		}
		if err != nil {
			if start > 0 {
				return "", &Error{fmt.Sprintf("Added %d of %d items, then: %s", start, len(ops), err)}
			}
			return "", err
		}
	}
	if info.List == "" {
		info.List = "getme"
	}
	return info.List, nil
}

// Truncate shortens a name to getme's limit without splitting a character.
func Truncate(name string) string {
	if len(name) <= MaxName {
		return name
	}
	cut := MaxName - len("…")
	for cut > 0 && !utf8.RuneStart(name[cut]) {
		cut--
	}
	return strings.TrimSpace(name[:cut]) + "…"
}

// retryable marks a failure where sending the same batch again is safe and
// might work.
type retryable struct{ error }

func (r *retryable) Unwrap() error { return r.error }

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	if c.BaseURL == "" {
		return &Error{"Connect getme in Settings first."}
	}
	client := c.HTTP
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, reader)
	if err != nil {
		return &Error{"That getme address isn't valid."}
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Grubmoire")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return &retryable{&Error{"Couldn't reach getme. " + netmsg.Describe(err, req.URL.Host,
			"If it's a name only your home network knows, use getme's container name instead, like http://getme:8080, or give Grubmoire's container your local DNS server with --dns.")}}
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode >= 300 {
		var failure struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		json.Unmarshal(data, &failure)
		var e error
		switch {
		case resp.StatusCode == http.StatusUnauthorized:
			e = &Error{"getme didn't accept the API token. Check it in Settings, or create a new one in getme."}
		case resp.StatusCode == http.StatusNotFound:
			e = &Error{"That address doesn't look like getme 3. Check the URL, and that getme is version 3 or later."}
		case failure.Error.Message != "":
			e = &Error{"getme said: " + failure.Error.Message}
		default:
			e = &Error{fmt.Sprintf("getme answered with an error (%d).", resp.StatusCode)}
		}
		if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
			return &retryable{e}
		}
		return e
	}
	if out != nil && json.Unmarshal(data, out) != nil {
		return &Error{"That address answered, but not like getme 3 does. Check the URL."}
	}
	return nil
}
