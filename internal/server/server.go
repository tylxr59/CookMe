// Package server serves the Grubmoire web app, its JSON API, recipe photos,
// and the setup, sign-in, and settings pages.
package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tylxr59/cookme/internal/getme"
	"github.com/tylxr59/cookme/internal/importer"
	"github.com/tylxr59/cookme/internal/recipes"
	"github.com/tylxr59/cookme/internal/store"
	"github.com/tylxr59/cookme/internal/thumbs"
	"github.com/tylxr59/cookme/web"
)

// Themes are the color palettes people can pick. The first is the default.
var Themes = []Theme{
	{"grove", "Grove"},
	{"ember", "Ember"},
	{"basil", "Basil"},
	{"saffron", "Saffron"},
	{"blueberry", "Blueberry"},
	{"plum", "Plum"},
	{"charcoal", "Charcoal"},
}

type Theme struct{ ID, Name string }

func validTheme(id string) bool {
	for _, t := range Themes {
		if t.ID == id {
			return true
		}
	}
	return false
}

// Options configures a Server.
type Options struct {
	Store    *store.Store
	Recipes  *recipes.Store
	DataDir  string
	Version  string
	Importer *importer.Client
	// GetmeHTTP is used to reach getme; nil means a default client.
	GetmeHTTP *http.Client
}

type Server struct {
	Options
	pages    map[string]*template.Template
	static   http.Handler
	assets   map[string]textAsset
	appPages pageCache
	thumbs   *thumbs.Maker
	limiter  *limiter
}

func New(opts Options) (*Server, error) {
	if opts.Importer == nil {
		opts.Importer = &importer.Client{}
	}
	srv := &Server{Options: opts, limiter: newLimiter(), pages: map[string]*template.Template{}}
	funcs := template.FuncMap{
		"date": func(t time.Time) string { return t.Format("Jan 2, 2006") },
	}
	for _, page := range []string{"app", "login", "setup", "settings"} {
		t, err := template.New("").Funcs(funcs).ParseFS(web.FS, "templates/base.html", "templates/"+page+".html")
		if err != nil {
			return nil, err
		}
		srv.pages[page] = t
	}
	static, err := fs.Sub(web.FS, "static")
	if err != nil {
		return nil, err
	}
	if srv.assets, err = textAssets(static); err != nil {
		return nil, err
	}
	if opts.Recipes != nil {
		srv.thumbs = thumbs.New(opts.Recipes.ImagesDir, filepath.Join(opts.DataDir, "thumbs"))
	}
	srv.static = http.StripPrefix("/static/", http.FileServerFS(static))
	return srv, nil
}

// Handler returns the full HTTP handler.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /static/", s.serveStatic)

	mux.HandleFunc("GET /setup", s.setupPage)
	mux.HandleFunc("POST /setup", s.setupSubmit)
	mux.HandleFunc("GET /login", s.loginPage)
	mux.HandleFunc("POST /login", s.loginSubmit)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /{$}", s.page(view, s.appPage))
	mux.HandleFunc("GET /settings", s.page(account, s.settingsPage))
	mux.HandleFunc("POST /settings", s.page(account, s.settingsSubmit))

	mux.HandleFunc("GET /images/{name}", s.page(view, s.serveImage))
	mux.HandleFunc("GET /recipes/{file}", s.page(view, s.serveMarkdown))

	mux.HandleFunc("GET /api/recipes", s.api(view, s.listRecipes))
	mux.HandleFunc("POST /api/recipes", s.api(edit, s.createRecipe))
	mux.HandleFunc("GET /api/recipes/{slug}", s.api(view, s.getRecipe))
	mux.HandleFunc("PUT /api/recipes/{slug}", s.api(edit, s.updateRecipe))
	mux.HandleFunc("DELETE /api/recipes/{slug}", s.api(edit, s.deleteRecipe))
	mux.HandleFunc("PUT /api/recipes/{slug}/image", s.api(edit, s.putImage))
	mux.HandleFunc("DELETE /api/recipes/{slug}/image", s.api(edit, s.deleteImage))
	mux.HandleFunc("POST /api/import", s.api(edit, s.importRecipe))
	mux.HandleFunc("POST /api/getme", s.api(edit, s.sendToGetme))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, apiError(404, "not_found", "Unknown API endpoint"))
	})
	return securityHeaders(compress(mux))
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		// Photos may be linked from other sites in hand-written recipes.
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https: http:; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) serveStatic(w http.ResponseWriter, r *http.Request) {
	// Pages link assets with ?v=<version>, so release builds can cache them hard.
	if s.Version != "dev" && r.URL.Query().Get("v") == s.Version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	if asset, ok := s.assets[r.URL.Path]; ok {
		asset.serve(w, r)
		return
	}
	s.static.ServeHTTP(w, r)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	err := s.Store.Ping(ctx)
	if err == nil {
		_, err = os.Stat(s.Recipes.Dir)
	}
	if err != nil {
		log.Printf("health check: %v", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "version": s.Version})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": s.Version})
}

// state is what every request needs to know about the instance.
type state struct {
	setupDone  bool
	protected  bool // sign-in is on: at least one account exists
	private    bool // signing in is needed to see recipes
	siteName   string
	theme      string
	getmeURL   string
	getmeToken string
}

func (s *Server) state(ctx context.Context) (state, error) {
	snap, err := s.Store.Snapshot(ctx)
	if err != nil {
		return state{}, err
	}
	settings, protected := snap.Settings, snap.HasUsers
	st := state{
		setupDone:  settings[store.SettingSetupComplete] != "",
		protected:  protected,
		private:    protected && settings[store.SettingPrivate] != "",
		siteName:   settings[store.SettingSiteName],
		theme:      settings[store.SettingTheme],
		getmeURL:   settings[store.SettingGetmeURL],
		getmeToken: settings[store.SettingGetmeToken],
	}
	if st.siteName == "" {
		st.siteName = "Grubmoire"
	}
	if !validTheme(st.theme) {
		st.theme = Themes[0].ID
	}
	return st, nil
}

func (s *Server) getme(st state) *getme.Client {
	return &getme.Client{BaseURL: st.getmeURL, Token: st.getmeToken, HTTP: s.GetmeHTTP}
}

// redirect sends a relative redirect so Grubmoire keeps working when a reverse
// proxy serves it under a subpath. Every page lives at the top level.
func redirect(w http.ResponseWriter, target string) {
	w.Header().Set("Location", target)
	w.WriteHeader(http.StatusSeeOther)
}

// Error is an API error with a message for people.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string { return e.Message }

func apiError(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}

// writeError answers with {"error": {"code", "message"}}, the same shape
// getme uses. Errors meant for people keep their message.
func writeError(w http.ResponseWriter, err error) {
	var (
		apiErr     *Error
		invalid    *recipes.ValidationError
		importErr  *importer.Error
		getmeErr   *getme.Error
		tooLarge   *http.MaxBytesError
		syntaxErr  *json.SyntaxError
		typeErr    *json.UnmarshalTypeError
		notFound   = errors.Is(err, recipes.ErrNotFound)
		conflicted = errors.Is(err, recipes.ErrConflict)
	)
	switch {
	case errors.As(err, &apiErr):
	case notFound:
		apiErr = apiError(404, "not_found", "That recipe doesn't exist. It may have been deleted.")
	case conflicted:
		apiErr = apiError(409, "conflict", "Someone else changed this recipe while you were editing. Reload it to see their changes.")
	case errors.As(err, &invalid):
		apiErr = apiError(422, "validation", invalid.Message)
	case errors.As(err, &importErr):
		apiErr = apiError(422, "import_failed", importErr.Message)
	case errors.As(err, &getmeErr):
		apiErr = apiError(502, "getme_failed", getmeErr.Message)
	case errors.As(err, &tooLarge):
		apiErr = apiError(413, "too_large", "That's too large to upload.")
	case errors.As(err, &syntaxErr), errors.As(err, &typeErr):
		apiErr = apiError(400, "bad_request", "The request wasn't valid JSON.")
	default:
		log.Printf("error: %v", err)
		apiErr = apiError(500, "server_error", "Something went wrong. Check Grubmoire's logs.")
	}
	writeJSON(w, apiErr.Status, map[string]any{"error": map[string]string{"code": apiErr.Code, "message": apiErr.Message}})
}

func (s *Server) render(w http.ResponseWriter, r *http.Request, page string, status int, data map[string]any) {
	data["Version"] = s.Version
	data["Themes"] = Themes
	if _, ok := data["Theme"]; !ok {
		if st, err := s.state(r.Context()); err == nil {
			data["Theme"] = st.theme
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := s.pages[page].ExecuteTemplate(w, "base", data); err != nil {
		log.Printf("render %s: %v", page, err)
	}
}

// renderBytes renders a page for the app page cache.
func (s *Server) renderBytes(page string, data map[string]any) ([]byte, error) {
	data["Version"] = s.Version
	data["Themes"] = Themes
	var buf bytes.Buffer
	if err := s.pages[page].ExecuteTemplate(&buf, "base", data); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Server) serverError(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	http.Error(w, "Something went wrong. Check the Grubmoire logs.", http.StatusInternalServerError)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// serveImage serves a photo. With ?w=400 or ?w=800 it serves a copy sized for
// a gallery card, or the photo itself when that's as good.
func (s *Server) serveImage(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if width, err := strconv.Atoi(r.URL.Query().Get("w")); err == nil && s.thumbs != nil {
		p, err := s.thumbs.Path(name, width)
		switch {
		case err == nil:
			s.serveFile(w, r, filepath.Dir(p), filepath.Base(p))
			return
		case errors.Is(err, fs.ErrNotExist):
			http.NotFound(w, r)
			return
		case !errors.Is(err, thumbs.ErrOriginal):
			log.Printf("thumbnail %s: %v", name, err)
		}
	}
	s.serveFile(w, r, s.Recipes.ImagesDir, name)
}

// Prune removes cached copies of photos that are gone, and makes any that
// are missing.
func (s *Server) Prune(ctx context.Context) {
	if s.thumbs != nil {
		s.thumbs.Prune()
		s.thumbs.Warm(ctx)
	}
}

// serveFile serves a file from dir without letting the name escape it.
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, dir, name string) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer root.Close()
	f, err := root.Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	http.ServeContent(w, r, name, info.ModTime(), f)
}

func (s *Server) serveMarkdown(w http.ResponseWriter, r *http.Request) {
	slug, ok := strings.CutSuffix(r.PathValue("file"), ".md")
	if !ok {
		http.NotFound(w, r)
		return
	}
	data, err := s.Recipes.Raw(slug)
	if errors.Is(err, recipes.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}
