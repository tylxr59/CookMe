package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tylxr59/cookme/internal/recipes"
	"github.com/tylxr59/cookme/internal/store"
	"golang.org/x/crypto/bcrypt"
)

func TestMain(m *testing.M) {
	store.PasswordCost = bcrypt.MinCost
	os.Exit(m.Run())
}

type harness struct {
	t       *testing.T
	srv     *httptest.Server
	store   *store.Store
	recipes *recipes.Store
	dir     string
	client  *http.Client // a browser: keeps cookies, doesn't follow redirects
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "recipes"), 0o755)
	os.WriteFile(filepath.Join(dir, "recipes", "toast.md"), []byte("---\ntitle: \"Toast\"\nimage: \"images/toast.jpg\"\n---\n\n# Toast\n\n## Ingredients\n\n- bread\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "images"), 0o755)
	os.WriteFile(filepath.Join(dir, "images", "toast.jpg"), jpeg, 0o644)
	os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("secret"), 0o644)
	st, err := store.Open(filepath.Join(dir, "cookme.db"))
	if err != nil {
		t.Fatal(err)
	}
	rs, err := recipes.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	app, err := New(Options{Store: st, Recipes: rs, DataDir: dir, Version: "test"})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app.Handler())
	t.Cleanup(func() { srv.Close(); st.Close() })
	return &harness{t, srv, st, rs, dir, browser()}
}

func browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

var jpeg = append([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F', 0}, make([]byte, 64)...)

func (h *harness) req(client *http.Client, method, path, body string, headers ...string) (*http.Response, string) {
	h.t.Helper()
	req, _ := http.NewRequest(method, h.srv.URL+path, strings.NewReader(body))
	switch {
	case strings.HasPrefix(body, "{"):
		req.Header.Set("Content-Type", "application/json")
	case strings.Contains(body, "="):
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := client.Do(req)
	if err != nil {
		h.t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

func (h *harness) do(method, path, body string, headers ...string) (*http.Response, string) {
	h.t.Helper()
	return h.req(h.client, method, path, body, headers...)
}

func (h *harness) status(client *http.Client, method, path, body string, want int) string {
	h.t.Helper()
	resp, b := h.req(client, method, path, body)
	if resp.StatusCode != want {
		h.t.Fatalf("%s %s: got %d (%s), want %d", method, path, resp.StatusCode, strings.TrimSpace(b), want)
	}
	return b
}

func (h *harness) setup(form string) {
	h.t.Helper()
	resp, body := h.do("POST", "/setup", form)
	if resp.StatusCode != 200 || !strings.Contains(body, "You're all set") {
		h.t.Fatalf("setup: %d %s", resp.StatusCode, body)
	}
}

const withAccount = "&username=alice&password=correcthorse&confirm=correcthorse"

func TestSetupWizard(t *testing.T) {
	h := newHarness(t)
	resp, _ := h.do("GET", "/", "")
	if resp.StatusCode != 303 || resp.Header.Get("Location") != "setup" {
		t.Fatalf("before setup: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	h.status(h.client, "GET", "/api/recipes", "", 503)
	if body := h.status(h.client, "GET", "/setup", "", 200); !strings.Contains(body, "Found 1 recipe ") {
		t.Fatal("setup doesn't mention existing recipes")
	}

	// Problems send you back to the step that has them.
	_, body := h.do("POST", "/setup", "name=&access=public")
	if !strings.Contains(body, `data-start="1"`) {
		t.Fatal("empty name accepted")
	}
	_, body = h.do("POST", "/setup", "name=Kitchen&access=public&username=alice&password=short&confirm=short")
	if !strings.Contains(body, `data-start="2"`) {
		t.Fatal("short password accepted")
	}
	_, body = h.do("POST", "/setup", "name=Kitchen&access=open&getme_url=ftp://nope")
	if !strings.Contains(body, `data-start="3"`) {
		t.Fatal("bad getme address accepted")
	}

	h.setup("name=Kitchen&access=public" + withAccount)
	if done, _ := h.store.Setting(t.Context(), store.SettingSetupComplete); done == "" {
		t.Fatal("setup not recorded")
	}
	// Setup can't run twice.
	resp, _ = h.do("POST", "/setup", "name=Hijack&access=open")
	if resp.StatusCode != 303 {
		t.Fatalf("second setup: %d", resp.StatusCode)
	}
	if name, _ := h.store.Setting(t.Context(), store.SettingSiteName); name != "Kitchen" {
		t.Fatalf("name changed to %q", name)
	}
}

// Each access mode, from the point of view of a visitor and a signed-in cook.
func TestAccessModes(t *testing.T) {
	recipe := `{"title":"Soup","ingredients":[{"items":["water"]}]}`
	for _, tc := range []struct {
		access                  string
		visitorView, visitorAdd int
	}{
		{"open", 200, 201},
		{"public", 200, 401},
		{"private", 401, 401},
	} {
		t.Run(tc.access, func(t *testing.T) {
			h := newHarness(t)
			form := "name=Kitchen&access=" + tc.access
			if tc.access != "open" {
				form += withAccount
			}
			h.setup(form)
			visitor := browser()
			h.status(visitor, "GET", "/api/recipes", "", tc.visitorView)
			h.status(visitor, "POST", "/api/recipes", recipe, tc.visitorAdd)
			wantImage := 200
			if tc.visitorView != 200 {
				wantImage = 303
			}
			h.status(visitor, "GET", "/images/toast.jpg", "", wantImage)
			h.status(visitor, "GET", "/recipes/toast.md", "", wantImage)

			page, _ := h.req(visitor, "GET", "/", "")
			if tc.visitorView == 200 && page.StatusCode != 200 || tc.visitorView != 200 && page.Header.Get("Location") != "login" {
				t.Fatalf("visitor page: %d %q", page.StatusCode, page.Header.Get("Location"))
			}
			settings, _ := h.req(visitor, "GET", "/settings", "")
			if tc.access == "open" && settings.StatusCode != 200 || tc.access != "open" && settings.StatusCode != 303 {
				t.Fatalf("visitor settings: %d", settings.StatusCode)
			}

			// The browser that ran setup is signed in and can do everything.
			h.status(h.client, "GET", "/api/recipes", "", 200)
			h.status(h.client, "POST", "/api/recipes", `{"title":"Stew"}`, 201)
			h.status(h.client, "GET", "/settings", "", 200)
		})
	}
}

func TestSignInAndLockout(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=private" + withAccount)
	visitor := browser()
	h.status(visitor, "POST", "/login", "username=alice&password=wrong", 401)
	resp, _ := h.req(visitor, "POST", "/login", "username=alice&password=correcthorse")
	if resp.StatusCode != 303 {
		t.Fatalf("sign in: %d", resp.StatusCode)
	}
	h.status(visitor, "GET", "/api/recipes", "", 200)
	h.req(visitor, "POST", "/logout", "")
	h.status(visitor, "GET", "/api/recipes", "", 401)

	for i := 0; i < 5; i++ {
		h.req(visitor, "POST", "/login", "username=alice&password=wrong")
	}
	h.status(visitor, "POST", "/login", "username=alice&password=correcthorse", 429)
}

func TestCrossSiteRequestsAreBlocked(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=open")
	for _, headers := range [][]string{
		{"Sec-Fetch-Site", "cross-site"},
		{"Origin", "https://evil.example"},
		{"Referer", "https://evil.example/page"},
	} {
		resp, _ := h.do("DELETE", "/api/recipes/toast", "", headers...)
		if resp.StatusCode != 403 {
			t.Fatalf("%v: %d", headers, resp.StatusCode)
		}
		resp, _ = h.do("POST", "/settings", "action=site&name=Pwned", headers...)
		if resp.StatusCode != 403 {
			t.Fatalf("settings %v: %d", headers, resp.StatusCode)
		}
	}
	resp, _ := h.do("DELETE", "/api/recipes/toast", "", "Origin", h.srv.URL)
	if resp.StatusCode != 204 {
		t.Fatalf("same-origin delete: %d", resp.StatusCode)
	}
}

func TestRecipeAPI(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=public" + withAccount)

	var created struct {
		Recipe recipes.Recipe `json:"recipe"`
	}
	body := h.status(h.client, "POST", "/api/recipes", `{"title":"Tomato Soup","tags":["soup"],"rating":6,"ingredients":[{"items":["tomatoes"]}],"directions":[{"heading":"Cook","items":["Simmer."]}]}`, 201)
	json.Unmarshal([]byte(body), &created)
	r := created.Recipe
	if r.Slug != "tomato-soup" || r.Rating != 6 || r.Directions[0].Heading != "Cook" {
		t.Fatalf("created: %#v", r)
	}
	file, _ := os.ReadFile(filepath.Join(h.dir, "recipes", "tomato-soup.md"))
	if !strings.Contains(string(file), "### Cook\n\n1. Simmer.") {
		t.Fatalf("file:\n%s", file)
	}

	r.Title = "Roasted Tomato Soup"
	update, _ := json.Marshal(r)
	h.status(h.client, "PUT", "/api/recipes/tomato-soup", string(update), 200)
	if body := h.status(h.client, "PUT", "/api/recipes/tomato-soup", string(update), 409); !strings.Contains(body, "conflict") {
		t.Fatal("stale save not reported as a conflict")
	}
	h.status(h.client, "PUT", "/api/recipes/missing", `{"title":"x"}`, 404)
	h.status(h.client, "POST", "/api/recipes", `{"title":""}`, 422)
	h.status(h.client, "POST", "/api/recipes", `not json`, 400)

	// Photos: uploaded, served, and checked.
	resp, body := h.do("PUT", "/api/recipes/tomato-soup/image", string(jpeg), "Content-Type", "image/jpeg")
	if resp.StatusCode != 200 {
		t.Fatalf("upload: %d %s", resp.StatusCode, body)
	}
	json.Unmarshal([]byte(body), &created)
	img, _ := h.do("GET", "/"+created.Recipe.Image, "")
	if img.StatusCode != 200 || img.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("photo: %d %q", img.StatusCode, img.Header.Get("Content-Type"))
	}
	h.status(h.client, "PUT", "/api/recipes/tomato-soup/image", "<svg onload=alert(1)>", 422)
	h.status(h.client, "DELETE", "/api/recipes/tomato-soup/image", "", 200)

	for _, path := range []string{"/images/..%2fsecret.txt", "/images/%2e%2e%2fcookme.db", "/sounds/..%2fsecret.txt", "/recipes/..%2fsecret.txt"} {
		if resp, _ := h.do("GET", path, ""); resp.StatusCode != 404 {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}

	md := h.status(h.client, "GET", "/recipes/toast.md", "", 200)
	if !strings.Contains(md, "# Toast") {
		t.Fatal("markdown not served")
	}
	h.status(h.client, "DELETE", "/api/recipes/toast?version=stale", "", 409)
	h.status(h.client, "DELETE", "/api/recipes/toast", "", 204)
	h.status(h.client, "GET", "/api/recipes/toast", "", 404)
}

func TestAppPageEmbedsRecipes(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen+%3C3&access=open")
	body := h.status(h.client, "GET", "/", "", 200)
	boot := regexp.MustCompile(`(?s)<script type="application/json" id="boot">(.*?)</script>`).FindStringSubmatch(body)
	if boot == nil {
		t.Fatal("no boot data")
	}
	var data struct {
		Site    struct{ Name string }
		CanEdit bool
		Recipes []recipes.Recipe
	}
	if err := json.Unmarshal([]byte(boot[1]), &data); err != nil {
		t.Fatalf("boot data isn't JSON: %v\n%s", err, boot[1])
	}
	if data.Site.Name != "Kitchen <3" || !data.CanEdit || len(data.Recipes) != 1 {
		t.Fatalf("boot: %#v", data)
	}
	if strings.Contains(boot[1], "<3") {
		t.Fatal("boot data not escaped for a script element")
	}
}

func TestSettings(t *testing.T) {
	h := newHarness(t)
	h.setup("name=Kitchen&access=public" + withAccount)

	h.do("POST", "/settings", "action=site&name=Our+Kitchen&theme=basil")
	st, _ := h.store.Settings(t.Context())
	if st[store.SettingSiteName] != "Our Kitchen" || st[store.SettingTheme] != "basil" {
		t.Fatalf("site settings: %v", st)
	}
	if body := h.status(h.client, "GET", "/", "", 200); !strings.Contains(body, `data-default-theme="basil"`) {
		t.Fatal("default theme not applied")
	}

	h.do("POST", "/settings", "action=access&access=private")
	h.status(browser(), "GET", "/api/recipes", "", 401)

	// A new person gets a temporary password and can sign in, but can't
	// change the cookbook's settings.
	_, body := h.do("POST", "/settings", "action=user_add&username=bob")
	password := regexp.MustCompile(`id="newPassword">([^<]+)<`).FindStringSubmatch(body)
	if password == nil {
		t.Fatal("no temporary password shown")
	}
	bob := browser()
	h.req(bob, "POST", "/login", "username=bob&password="+url.QueryEscape(password[1]))
	h.status(bob, "POST", "/api/recipes", `{"title":"Bob's Chili"}`, 201)
	h.status(bob, "POST", "/settings", "action=site&name=Bob", 403)
	h.status(bob, "POST", "/settings", "action=getme&getme_url=http://evil.example", 403)

	// Turning sign-in off opens everything up again.
	h.do("POST", "/settings", "action=signin_off&current=correcthorse")
	h.status(browser(), "POST", "/api/recipes", `{"title":"Open Soup"}`, 201)
}

// fakeGetme stands in for a getme 3 server with sign-in on.
func fakeGetme(t *testing.T) (*httptest.Server, *[]string) {
	var added []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer getme_token" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"code":"unauthorized","message":"Invalid API token"}}`))
			return
		}
		switch r.URL.Path {
		case "/api/me":
			w.Write([]byte(`{"list":"Groceries","sign_in_required":true,"user":{"username":"alice","admin":true}}`))
		case "/api/list/operations":
			var body struct{ Operations []struct{ Name string } }
			json.NewDecoder(r.Body).Decode(&body)
			for _, op := range body.Operations {
				added = append(added, op.Name)
			}
			w.Write([]byte(`{"revision":1,"items":[],"results":[]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &added
}

func TestGetme(t *testing.T) {
	h := newHarness(t)
	getme, added := fakeGetme(t)
	h.setup("name=Kitchen&access=public" + withAccount)
	h.status(h.client, "POST", "/api/getme", `{"items":["milk"]}`, 409)

	_, body := h.do("POST", "/settings", "action=getme&getme_url="+url.QueryEscape(getme.URL)+"&getme_token=getme_wrong")
	if !strings.Contains(body, "didn&#39;t accept the API token") {
		t.Fatal("bad token not reported")
	}
	_, body = h.do("POST", "/settings", "action=getme&getme_url="+url.QueryEscape(getme.URL+"/")+"&getme_token=getme_token")
	if !strings.Contains(body, "Groceries") {
		t.Fatalf("connect: %s", body)
	}
	// Saving again without a token keeps it, but only for the same address.
	_, body = h.do("POST", "/settings", "action=getme&getme_url="+url.QueryEscape(getme.URL))
	if !strings.Contains(body, "Connected to your getme list") {
		t.Fatal("saved token not kept")
	}
	_, body = h.do("POST", "/settings", "action=getme&getme_url=http://127.0.0.1:1")
	if !strings.Contains(body, "Couldn&#39;t reach getme") {
		t.Fatal("unreachable address not reported")
	}

	h.status(browser(), "POST", "/api/getme", `{"items":["milk"]}`, 401)
	body = h.status(h.client, "POST", "/api/getme", `{"items":["milk"," ","eggs"]}`, 200)
	if !strings.Contains(body, `"added":2`) || !strings.Contains(body, `"list":"Groceries"`) || len(*added) != 2 {
		t.Fatalf("send: %s %v", body, *added)
	}
	h.do("POST", "/settings", "action=getme_off")
	h.status(h.client, "POST", "/api/getme", `{"items":["milk"]}`, 409)
}

func TestSecurityHeaders(t *testing.T) {
	h := newHarness(t)
	resp, _ := h.do("GET", "/setup", "")
	for _, header := range []string{"Content-Security-Policy", "X-Content-Type-Options", "X-Frame-Options"} {
		if resp.Header.Get(header) == "" {
			t.Errorf("missing %s", header)
		}
	}
	if resp, _ := h.do("GET", "/healthz", ""); resp.StatusCode != 200 {
		t.Fatalf("healthz: %d", resp.StatusCode)
	}
}
