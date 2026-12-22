package server

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/tylxr59/cookme/internal/recipes"
	"github.com/tylxr59/cookme/internal/store"
)

const sessionCookie = "cookme_session"

type ctxKey struct{}

// access is what a request may do.
type access int

const (
	view    access = iota // see recipes
	edit                  // add, change, and delete recipes; send to getme
	account               // open settings
)

type reqInfo struct {
	state
	user *store.User // nil when nobody is signed in
}

func (i reqInfo) signedIn() bool { return i.user != nil }
func (i reqInfo) admin() bool    { return i.user != nil && i.user.Admin }

// canView: everyone on an open or public cookbook, only people with an
// account on a private one.
func (i reqInfo) canView() bool { return !i.protected || !i.private || i.signedIn() }

// canEdit: everyone on an open cookbook, otherwise people with an account.
func (i reqInfo) canEdit() bool { return !i.protected || i.signedIn() }

// canManage: changes to the whole cookbook, like its name and getme.
func (i reqInfo) canManage() bool { return !i.protected || i.admin() }

func (i reqInfo) allows(need access) bool {
	switch need {
	case view:
		return i.canView()
	case edit, account:
		return i.canEdit()
	}
	return false
}

func infoFrom(ctx context.Context) reqInfo { return ctx.Value(ctxKey{}).(reqInfo) }

func with(r *http.Request, info reqInfo) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), ctxKey{}, info))
}

// identify works out the instance state and who is signed in.
func (s *Server) identify(r *http.Request) (reqInfo, error) {
	st, err := s.state(r.Context())
	if err != nil {
		return reqInfo{}, err
	}
	info := reqInfo{state: st}
	if st.protected {
		user, ok, err := s.Store.SessionUser(r.Context(), sessionValue(r))
		if err != nil {
			return reqInfo{}, err
		}
		if ok {
			info.user = &user
		}
	}
	return info, nil
}

// page guards an HTML page: setup must be done, and the visitor must be
// allowed in, or they're sent to sign in.
func (s *Server) page(need access, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		info, err := s.identify(r)
		if err != nil {
			s.serverError(w, err)
			return
		}
		if !info.setupDone {
			redirect(w, "setup")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !sameOrigin(r) {
			http.Error(w, "Cross-site request blocked", http.StatusForbidden)
			return
		}
		if !info.allows(need) {
			redirect(w, "login")
			return
		}
		next(w, with(r, info))
	}
}

// api guards a JSON endpoint the same way, answering with JSON errors.
func (s *Server) api(need access, next func(http.ResponseWriter, *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		limit := int64(1 << 20)
		if strings.HasSuffix(r.URL.Path, "/image") {
			limit = recipes.MaxImageSize + 1
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		info, err := s.identify(r)
		if err != nil {
			writeError(w, err)
			return
		}
		if !info.setupDone {
			writeError(w, apiError(503, "setup_required", "Finish setting up Grubmoire in a browser first"))
			return
		}
		if r.Method != http.MethodGet && !sameOrigin(r) {
			writeError(w, apiError(403, "forbidden", "Cross-site request blocked"))
			return
		}
		if !info.allows(need) {
			if info.signedIn() {
				writeError(w, apiError(403, "forbidden", "You can't do that"))
			} else {
				writeError(w, apiError(401, "unauthorized", "Sign in first"))
			}
			return
		}
		if err := next(w, with(r, info)); err != nil {
			writeError(w, err)
		}
	}
}

// sameOrigin rejects browser requests sent from another site. Requests with
// no Origin or Referer (curl, scripts) pass.
func sameOrigin(r *http.Request) bool {
	switch r.Header.Get("Sec-Fetch-Site") {
	case "same-origin", "none":
		return true
	case "cross-site", "same-site":
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		origin = r.Header.Get("Referer")
	}
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func sessionValue(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func secureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token, expires, err := s.Store.CreateSession(r.Context(), userID)
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, Secure: secureRequest(r), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

func clearSession(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: secureRequest(r), SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) loginPage(w http.ResponseWriter, r *http.Request) {
	info, err := s.identify(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !info.setupDone {
		redirect(w, "setup")
		return
	}
	if !info.protected || info.signedIn() {
		redirect(w, "./")
		return
	}
	s.render(w, r, "login", http.StatusOK, map[string]any{"Name": info.siteName, "Private": info.private})
}

func (s *Server) loginSubmit(w http.ResponseWriter, r *http.Request) {
	st, err := s.state(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !st.setupDone || !st.protected {
		redirect(w, "./")
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "Cross-site request blocked", http.StatusForbidden)
		return
	}
	username := strings.TrimSpace(r.PostFormValue("username"))
	fail := func(status int, message string) {
		s.render(w, r, "login", status, map[string]any{"Name": st.siteName, "Private": st.private, "Error": message, "Username": username})
	}
	ip := clientIP(r)
	if wait := s.limiter.blocked(ip); wait > 0 {
		fail(http.StatusTooManyRequests, "Too many tries. Wait "+humanWait(wait)+" and try again.")
		return
	}
	user, ok, err := s.Store.Authenticate(r.Context(), username, r.PostFormValue("password"))
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !ok {
		s.limiter.fail(ip)
		fail(http.StatusUnauthorized, "That username and password don't match.")
		return
	}
	s.limiter.reset(ip)
	if err := s.startSession(w, r, user.ID); err != nil {
		s.serverError(w, err)
		return
	}
	redirect(w, "./")
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		http.Error(w, "Cross-site request blocked", http.StatusForbidden)
		return
	}
	if token := sessionValue(r); token != "" {
		if err := s.Store.DeleteSession(r.Context(), token); err != nil {
			s.serverError(w, err)
			return
		}
	}
	clearSession(w, r)
	redirect(w, "./")
}

func humanWait(d time.Duration) string {
	if d < time.Minute {
		return "a few seconds"
	}
	if d < 2*time.Minute {
		return "a minute"
	}
	return "a few minutes"
}

// limiter slows password guessing: after 5 failures from one address, each
// further failure locks it out for twice as long, up to 15 minutes. Behind a
// reverse proxy every client shares the proxy's address, which still caps
// the guessing rate; signed-in browsers are unaffected.
type limiter struct {
	mu   sync.Mutex
	now  func() time.Time
	byIP map[string]*attempts
}

type attempts struct {
	fails int
	until time.Time
	last  time.Time
}

func newLimiter() *limiter { return &limiter{now: time.Now, byIP: map[string]*attempts{}} }

func (l *limiter) blocked(ip string) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if a := l.byIP[ip]; a != nil {
		return a.until.Sub(l.now())
	}
	return 0
}

func (l *limiter) fail(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if len(l.byIP) > 10000 {
		for k, a := range l.byIP {
			if now.Sub(a.last) > time.Hour {
				delete(l.byIP, k)
			}
		}
	}
	a := l.byIP[ip]
	if a == nil || now.Sub(a.last) > time.Hour {
		a = &attempts{}
		l.byIP[ip] = a
	}
	a.fails++
	a.last = now
	if a.fails >= 5 {
		lock := 30 * time.Second << min(a.fails-5, 5)
		a.until = now.Add(min(lock, 15*time.Minute))
	}
}

func (l *limiter) reset(ip string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.byIP, ip)
}
