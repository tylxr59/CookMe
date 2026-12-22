package server

import (
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tylxr59/cookme/internal/getme"
	"github.com/tylxr59/cookme/internal/store"
)

const maxSiteName = 60

// appPage is the cookbook itself: one page that shows the gallery, a recipe,
// or the editor depending on its query string. Recipes are embedded so it
// renders without waiting on the API.
func (s *Server) appPage(w http.ResponseWriter, r *http.Request) {
	info := infoFrom(r.Context())
	l, err := s.Recipes.Listing()
	if err != nil {
		s.serverError(w, err)
		return
	}
	var user any
	if info.user != nil {
		user = map[string]any{"username": info.user.Username, "admin": info.user.Admin}
	}
	boot := map[string]any{
		"site":      map[string]any{"name": info.siteName, "theme": info.theme},
		"user":      user,
		"protected": info.protected,
		"private":   info.private,
		"canEdit":   info.canEdit(),
		"getme":     info.canEdit() && info.getmeURL != "",
		"listETag":  l.ETag,
		"version":   s.Version,
	}
	// Everything on the page but the recipes is in rest, so with the list's
	// ETag it names the page.
	rest, err := json.Marshal(boot)
	if err != nil {
		s.serverError(w, err)
		return
	}
	page, err := s.appPages.get(l.ETag, string(rest), func() ([]byte, error) {
		// The recipes are already encoded; splice them in rather than
		// encode every recipe again. json.Marshal escapes <, >, &, U+2028
		// and U+2029, so this can't end the <script> element it's in.
		data := make([]byte, 0, len(l.JSON)+len(rest)+16)
		data = append(data, `{"recipes":`...)
		data = append(data, l.JSON...)
		data = append(data, ',')
		data = append(data, rest[1:]...)
		return s.renderBytes("app", map[string]any{"Name": info.siteName, "Theme": info.theme, "Boot": template.JS(data)})
	})
	if err != nil {
		s.serverError(w, err)
		return
	}
	page.serve(w, r)
}

func cleanSiteName(raw string) (string, string) {
	name := strings.Join(strings.Fields(raw), " ")
	if name == "" {
		return "", "Give your cookbook a name."
	}
	if utf8.RuneCountInString(name) > maxSiteName {
		return "", "Keep the name under 60 characters."
	}
	return name, ""
}

// setupPage is the first-run wizard. It only exists until setup finishes.
func (s *Server) setupPage(w http.ResponseWriter, r *http.Request) {
	st, err := s.state(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	if st.setupDone {
		redirect(w, "./")
		return
	}
	s.render(w, r, "setup", http.StatusOK, map[string]any{
		"Name": "Grubmoire", "Access": "public", "Step": 1, "Existing": s.Recipes.Count(),
	})
}

func (s *Server) setupSubmit(w http.ResponseWriter, r *http.Request) {
	st, err := s.state(r.Context())
	if err != nil {
		s.serverError(w, err)
		return
	}
	if st.setupDone {
		redirect(w, "./")
		return
	}
	if !sameOrigin(r) {
		http.Error(w, "Cross-site request blocked", http.StatusForbidden)
		return
	}
	ctx := r.Context()
	access := r.PostFormValue("access")
	if access != "private" && access != "open" {
		access = "public"
	}
	protect := access != "open"
	username := strings.TrimSpace(r.PostFormValue("username"))
	data := map[string]any{
		"Name": r.PostFormValue("name"), "Access": access, "Username": username,
		"GetmeURL": r.PostFormValue("getme_url"), "Existing": s.Recipes.Count(),
	}
	fail := func(step int, message string) {
		data["Step"], data["Error"] = step, message
		s.render(w, r, "setup", http.StatusUnprocessableEntity, data)
	}
	name, problem := cleanSiteName(r.PostFormValue("name"))
	if problem != "" {
		fail(1, problem)
		return
	}
	password := r.PostFormValue("password")
	if protect {
		if problem := store.ValidateUsername(username); problem != "" {
			fail(2, problem)
			return
		}
		if problem := store.ValidatePassword(password, r.PostFormValue("confirm")); problem != "" {
			fail(2, problem)
			return
		}
	}
	getmeURL, err := getme.NormalizeURL(r.PostFormValue("getme_url"))
	if err != nil {
		fail(3, err.Error())
		return
	}
	getmeToken := strings.TrimSpace(r.PostFormValue("getme_token"))
	getmeList := ""
	if getmeURL != "" {
		info, err := (&getme.Client{BaseURL: getmeURL, Token: getmeToken, HTTP: s.GetmeHTTP}).Check(ctx)
		if err != nil {
			fail(3, err.Error()+" You can also skip this and connect getme later in Settings.")
			return
		}
		getmeList = info.List
	}

	settings := map[string]string{
		store.SettingSiteName:   name,
		store.SettingGetmeURL:   getmeURL,
		store.SettingGetmeToken: getmeToken,
	}
	if access == "private" {
		settings[store.SettingPrivate] = "1"
	}
	for k, v := range settings {
		if err := s.Store.SetSetting(ctx, k, v); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if protect {
		admin, err := s.Store.CreateUser(ctx, username, password, true)
		if err != nil {
			s.serverError(w, err)
			return
		}
		if err := s.startSession(w, r, admin.ID); err != nil {
			s.serverError(w, err)
			return
		}
	}
	if err := s.Store.SetSetting(ctx, store.SettingSetupComplete, "1"); err != nil {
		s.serverError(w, err)
		return
	}
	s.render(w, r, "setup", http.StatusOK, map[string]any{
		"Done": true, "Name": name, "Access": access, "GetmeList": getmeList, "Existing": s.Recipes.Count(),
	})
}

// notice is a confirmation shown in the settings section it's about, so it's
// in view wherever the page lands after saving.
type notice struct{ Section, Text string }

var notices = map[string]notice{
	"site":         {"site", "Saved."},
	"access":       {"access", "Saved who can see your recipes."},
	"getme_off":    {"getme", "Disconnected from getme."},
	"signin_on":    {"people", "Sign-in is on, and you're the admin. Add the people who cook with you here."},
	"signin_off":   {"signin", "Sign-in is off. Anyone with the link can see and change your recipes."},
	"password_new": {"password", "Password changed. Your other signed-in browsers were signed out."},
	"user_removed": {"people", "Removed. They've been signed out."},
	"user_admin":   {"people", "Admin access updated."},
}

func (s *Server) settingsData(r *http.Request) (map[string]any, error) {
	info := infoFrom(r.Context())
	data := map[string]any{
		"Name": info.siteName, "Theme": info.theme, "Protected": info.protected, "Private": info.private,
		"Me": info.user, "Admin": info.admin(), "CanManage": info.canManage(),
		"GetmeURL": info.getmeURL, "GetmeTokenHint": tokenHint(info.getmeToken),
		"RecipeCount": s.Recipes.Count(),
		"Notice":      notices[r.URL.Query().Get("saved")], "Errors": map[string]string{},
	}
	if info.admin() {
		users, err := s.Store.Users(r.Context())
		if err != nil {
			return nil, err
		}
		data["Users"] = users
	}
	return data, nil
}

func tokenHint(token string) string {
	if len(token) < 8 {
		return ""
	}
	return token[len(token)-4:]
}

func (s *Server) settingsPage(w http.ResponseWriter, r *http.Request) {
	data, err := s.settingsData(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.render(w, r, "settings", http.StatusOK, data)
}

func (s *Server) settingsSubmit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	info := infoFrom(ctx)
	data, err := s.settingsData(r)
	if err != nil {
		s.serverError(w, err)
		return
	}
	data["Notice"] = notice{}
	fail := func(section, message string) {
		data["Errors"].(map[string]string)[section] = message
		s.render(w, r, "settings", http.StatusUnprocessableEntity, data)
	}
	forbidden := func() { http.Error(w, "Only an admin can do that", http.StatusForbidden) }
	// rerender shows something only this response should, like a temporary
	// password or the result of connecting getme.
	rerender := func(key string, value any) {
		if data, err = s.settingsData(r); err != nil {
			s.serverError(w, err)
			return
		}
		data[key] = value
		s.render(w, r, "settings", http.StatusOK, data)
	}
	set := func(key, value string) bool {
		if err := s.Store.SetSetting(ctx, key, value); err != nil {
			s.serverError(w, err)
			return false
		}
		return true
	}
	// checkCurrent verifies the signed-in user's password, with the same
	// lockout as sign-in so a stolen session can't be used to guess it.
	checkCurrent := func(section string) bool {
		ip := clientIP(r)
		if wait := s.limiter.blocked(ip); wait > 0 {
			fail(section, "Too many tries. Wait "+humanWait(wait)+" and try again.")
			return false
		}
		_, ok, err := s.Store.Authenticate(ctx, info.user.Username, r.PostFormValue("current"))
		if err != nil {
			s.serverError(w, err)
			return false
		}
		if !ok {
			s.limiter.fail(ip)
			fail(section, "Your current password isn't right.")
			return false
		}
		s.limiter.reset(ip)
		return true
	}
	formID := func() int64 {
		id, _ := strconv.ParseInt(r.PostFormValue("id"), 10, 64)
		return id
	}

	action := r.PostFormValue("action")
	switch action {
	case "site", "getme", "getme_off", "access":
		if !info.canManage() {
			forbidden()
			return
		}
	}
	switch action {
	case "site":
		name, problem := cleanSiteName(r.PostFormValue("name"))
		if problem != "" {
			fail("site", problem)
			return
		}
		theme := r.PostFormValue("theme")
		if !validTheme(theme) {
			theme = Themes[0].ID
		}
		if set(store.SettingSiteName, name) && set(store.SettingTheme, theme) {
			redirect(w, "settings?saved=site")
		}
		return
	case "access":
		if !info.protected {
			redirect(w, "settings")
			return
		}
		private := ""
		if r.PostFormValue("access") == "private" {
			private = "1"
		}
		if set(store.SettingPrivate, private) {
			redirect(w, "settings?saved=access#access")
		}
		return
	case "getme":
		url, err := getme.NormalizeURL(r.PostFormValue("getme_url"))
		if err != nil {
			fail("getme", err.Error())
			return
		}
		if url == "" {
			fail("getme", "Enter getme's address, like https://list.example.com.")
			return
		}
		token := strings.TrimSpace(r.PostFormValue("getme_token"))
		// A saved token is only ever sent to the address it was saved for.
		if token == "" && url == info.getmeURL {
			token = info.getmeToken
		}
		result, err := (&getme.Client{BaseURL: url, Token: token, HTTP: s.GetmeHTTP}).Check(ctx)
		if err != nil {
			data["GetmeURL"] = url
			fail("getme", err.Error())
			return
		}
		if set(store.SettingGetmeURL, url) && set(store.SettingGetmeToken, token) {
			rerender("Notice", notice{"getme", "Connected to your getme list “" + result.List + "”. Recipes now have an Add to getme button."})
		}
		return
	case "getme_off":
		if set(store.SettingGetmeURL, "") && set(store.SettingGetmeToken, "") {
			redirect(w, "settings?saved=getme_off#getme")
		}
		return
	case "signin_on":
		if info.protected {
			redirect(w, "settings")
			return
		}
		username := strings.TrimSpace(r.PostFormValue("username"))
		if problem := store.ValidateUsername(username); problem != "" {
			fail("signin", problem)
			return
		}
		password := r.PostFormValue("password")
		if problem := store.ValidatePassword(password, r.PostFormValue("confirm")); problem != "" {
			fail("signin", problem)
			return
		}
		private := ""
		if r.PostFormValue("access") == "private" {
			private = "1"
		}
		if !set(store.SettingPrivate, private) {
			return
		}
		admin, err := s.Store.CreateUser(ctx, username, password, true)
		if err != nil {
			s.serverError(w, err)
			return
		}
		if err := s.startSession(w, r, admin.ID); err != nil {
			s.serverError(w, err)
			return
		}
		redirect(w, "settings?saved=signin_on#people")
		return
	}

	// Everything below belongs to a signed-in account.
	if !info.signedIn() {
		redirect(w, "settings")
		return
	}
	me := info.user
	switch action {
	case "password_change":
		if !checkCurrent("password") {
			return
		}
		password := r.PostFormValue("password")
		if problem := store.ValidatePassword(password, r.PostFormValue("confirm")); problem != "" {
			fail("password", problem)
			return
		}
		if err := s.Store.SetPassword(ctx, me.ID, password); err != nil {
			s.serverError(w, err)
			return
		}
		// Changing a password signs out all your sessions; keep this one.
		if err := s.startSession(w, r, me.ID); err != nil {
			s.serverError(w, err)
			return
		}
		redirect(w, "settings?saved=password_new#password")
	case "user_add", "user_reset", "user_admin", "user_remove", "signin_off":
		if !me.Admin {
			forbidden()
			return
		}
		s.adminAction(w, r, action, me, fail, rerender, checkCurrent, formID())
	default:
		http.Error(w, "Unknown settings action", http.StatusBadRequest)
	}
}

// adminAction handles people management. Admins can't demote or remove
// themselves, which also guarantees an admin always remains.
func (s *Server) adminAction(w http.ResponseWriter, r *http.Request, action string, me *store.User,
	fail func(string, string), rerender func(string, any), checkCurrent func(string) bool, id int64) {
	ctx := r.Context()
	if id == me.ID && (action == "user_admin" || action == "user_remove") {
		fail("people", "You can't change your own admin access or remove yourself. Ask another admin.")
		return
	}
	switch action {
	case "user_add":
		username := strings.TrimSpace(r.PostFormValue("username"))
		if problem := store.ValidateUsername(username); problem != "" {
			fail("people", problem)
			return
		}
		password := store.TemporaryPassword()
		user, err := s.Store.CreateUser(ctx, username, password, r.PostFormValue("admin") == "on")
		if errors.Is(err, store.ErrUsernameTaken) {
			fail("people", "Someone already has that username.")
			return
		}
		if err != nil {
			s.serverError(w, err)
			return
		}
		rerender("NewPassword", map[string]string{"Username": user.Username, "Password": password, "Added": "1"})
	case "user_reset":
		user, err := s.Store.User(ctx, id)
		if err != nil {
			fail("people", "That person no longer exists.")
			return
		}
		password := store.TemporaryPassword()
		if err := s.Store.SetPassword(ctx, id, password); err != nil {
			s.serverError(w, err)
			return
		}
		if id == me.ID {
			if err := s.startSession(w, r, me.ID); err != nil {
				s.serverError(w, err)
				return
			}
		}
		rerender("NewPassword", map[string]string{"Username": user.Username, "Password": password})
	case "user_admin":
		if err := s.Store.SetAdmin(ctx, id, r.PostFormValue("admin") == "on"); err != nil {
			s.serverError(w, err)
			return
		}
		redirect(w, "settings?saved=user_admin#people")
	case "user_remove":
		if err := s.Store.DeleteUser(ctx, id); err != nil {
			s.serverError(w, err)
			return
		}
		redirect(w, "settings?saved=user_removed#people")
	case "signin_off":
		if !checkCurrent("signin_off") {
			return
		}
		if err := s.Store.DeleteAllUsers(ctx); err != nil {
			s.serverError(w, err)
			return
		}
		if err := s.Store.SetSetting(ctx, store.SettingPrivate, ""); err != nil {
			s.serverError(w, err)
			return
		}
		clearSession(w, r)
		redirect(w, "settings?saved=signin_off#signin")
	}
}
