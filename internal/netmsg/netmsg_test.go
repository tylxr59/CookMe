package netmsg

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, url string) error {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(url)
	if err == nil {
		resp.Body.Close()
		t.Fatalf("GET %s worked", url)
	}
	return err
}

func TestDescribe(t *testing.T) {
	// A port nothing listens on.
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	closed := l.Addr().String()
	l.Close()

	plain := httptest.NewServer(http.NotFoundHandler())
	defer plain.Close()
	selfSigned := httptest.NewTLSServer(http.NotFoundHandler())
	defer selfSigned.Close()

	for name, tc := range map[string]struct {
		err  error
		want string
	}{
		"no such name": {get(t, "http://cookme-test.invalid/"), "couldn't find"},
		"refused":      {get(t, "http://"+closed+"/"), "refused the connection"},
		"not https":    {get(t, strings.Replace(plain.URL, "http:", "https:", 1)), "doesn't use HTTPS"},
		"untrusted":    {get(t, selfSigned.URL), "isn't trusted"},
		"timeout":      {context.DeadlineExceeded, "didn't answer in time"},
	} {
		if got := Describe(tc.err, "example.test", "Try the container name."); !strings.Contains(got, tc.want) {
			t.Errorf("%s: %q, want it to mention %q (error was %v)", name, got, tc.want, tc.err)
		}
	}
	if got := Describe(get(t, "http://cookme-test.invalid/"), "x", "Try the container name."); !strings.HasSuffix(got, "Try the container name.") {
		t.Errorf("DNS hint missing: %q", got)
	}
}
