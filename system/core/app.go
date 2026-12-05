// Package core = system/core CI3: router HMVC, controller, input, output, loader.
package core

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/session"
)

type Handler func(c *Context)

// Methods = method publik sebuah controller. Hanya yang terdaftar bisa diakses.
type Methods map[string]Handler

type route struct {
	verb, target string
	re           *regexp.Regexp
}

type App struct {
	DB          *database.DB
	Sessions    *session.Manager
	BaseURL     string
	ViewPath    string
	Production  bool
	TrustProxy  bool
	MaxBody     int64
	controllers map[string]Methods
	routes      []route
	hooks       []func(c *Context) bool
	fallback    http.Handler
	// GoPaths: saat LegacyPHP aktif, hanya awalan URL ini yang ditangani Go.
	GoPaths []string
	// Shared = data yang tersedia di semua view.
	Shared func(c *Context) map[string]any
}

func New() *App {
	return &App{ViewPath: "application/views", MaxBody: 10 << 20, controllers: map[string]Methods{}}
}

// Controller mendaftarkan "modul/controller".
func (a *App) Controller(name string, m Methods) { a.controllers[strings.ToLower(name)] = m }

// Route = $route['pola'] = 'modul/controller/method/$1'. Mendukung (:num), (:any), regex.
func (a *App) Route(pattern, target string, verb ...string) {
	p := strings.NewReplacer("(:num)", "([0-9]+)", "(:any)", "([^/]+)").Replace(pattern)
	v := ""
	if len(verb) > 0 {
		v = strings.ToUpper(verb[0])
	}
	a.routes = append(a.routes, route{v, target, regexp.MustCompile("^(?:" + p + ")$")})
}

// Hook = pre_controller hook; return false untuk menghentikan request.
func (a *App) Hook(h func(c *Context) bool) { a.hooks = append(a.hooks, h) }

// LegacyPHP meneruskan URL yang belum dipindah ke aplikasi PHP lama.
func (a *App) LegacyPHP(target string) error {
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return errors.New("LEGACY_PHP_URL tidak valid")
	}
	a.fallback = &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.SetURL(u)
		p.Out.Host = p.In.Host
		p.SetXForwarded()
	}}
	return nil
}

func (a *App) resolve(verb, path string) (Handler, []string) {
	if path != "" {
		for _, r := range a.routes {
			if r.verb != "" && r.verb != verb {
				continue
			}
			if m := r.re.FindStringSubmatchIndex(path); m != nil {
				path = string(r.re.ExpandString(nil, r.target, path, m))
				break
			}
		}
	} else {
		for _, r := range a.routes {
			if r.re.String() == "^(?:default_controller)$" {
				path = r.target
			}
		}
	}
	if path == "" {
		return nil, nil
	}
	s := strings.Split(path, "/")
	try := func(ctrl, method string, rest []string) (Handler, []string) {
		if strings.HasPrefix(method, "_") {
			return nil, nil
		}
		if m, ok := a.controllers[strings.ToLower(ctrl)]; ok {
			if h, ok := m[method]; ok {
				return h, rest
			}
		}
		return nil, nil
	}
	pick := func(i int) (string, []string) {
		if len(s) > i {
			return s[i], s[i+1:]
		}
		return "index", nil
	}
	if len(s) >= 2 { // modul/controller/method/args
		m, rest := pick(2)
		if h, r := try(s[0]+"/"+s[1], m, rest); h != nil {
			return h, r
		}
	}
	m, rest := pick(1) // controller/method, atau modul dengan controller senama
	if h, r := try(s[0], m, rest); h != nil {
		return h, r
	}
	return try(s[0]+"/"+s[0], m, rest)
}

func (a *App) ownedByGo(path string) bool {
	for _, p := range a.GoPaths {
		p = strings.Trim(strings.TrimSpace(p), "/")
		if p == "*" || (p != "" && (path == p || strings.HasPrefix(path, p+"/"))) {
			return true
		}
	}
	return false
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(r.URL.Path, "/")
	h, args := a.resolve(r.Method, path)
	if a.fallback != nil && !a.ownedByGo(path) {
		h = nil
	}
	if h == nil && a.fallback != nil {
		a.fallback.ServeHTTP(w, r)
		return
	}
	head := w.Header()
	head.Set("X-Content-Type-Options", "nosniff")
	head.Set("X-Frame-Options", "SAMEORIGIN")
	head.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	head.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'self'")
	r.Body = http.MaxBytesReader(w, r.Body, a.MaxBody)
	c := &Context{App: a, W: w, R: r, Args: args, status: 200}
	if a.DB != nil {
		c.DB = a.DB.WithContext(r.Context())
	}
	c.Session = a.Sessions.Start(r)
	defer func() {
		if p := recover(); p != nil {
			log.Printf("panic %s %s: %v", r.Method, r.URL.Path, p)
			msg := "Terjadi kesalahan pada server."
			if !a.Production {
				msg = template.HTMLEscapeString(toString(p))
			}
			c.body.Reset()
			c.status, c.redirect = 500, ""
			c.body.WriteString("<h1>500</h1><p>" + msg + "</p>")
		}
		c.flush()
	}()
	if h == nil {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" {
		token := r.Header.Get("X-CSRF-Token")
		if token == "" {
			token = r.PostFormValue("csrf_token")
		}
		want := c.Session.Userdata("_csrf")
		if want == "" || subtle.ConstantTimeCompare([]byte(token), []byte(want)) != 1 {
			c.Abort(403, "Token CSRF tidak valid. Muat ulang halaman.")
			return
		}
	}
	for _, hook := range a.hooks {
		if !hook(c) {
			return
		}
	}
	h(c)
}

func toString(v any) string {
	if e, ok := v.(error); ok {
		return e.Error()
	}
	if s, ok := v.(string); ok {
		return s
	}
	return "error"
}

// Context menggantikan "super object" $this di CI3, satu per request.
type Context struct {
	App      *App
	W        http.ResponseWriter
	R        *http.Request
	DB       *database.DB
	Session  *session.Session
	Args     []string
	Data     map[string]any
	body     bytes.Buffer
	status   int
	redirect string
}

func (c *Context) flush() {
	if err := c.Session.Save(c.W); err != nil {
		log.Printf("session: %v", err)
		http.Error(c.W, "session error", 500)
		return
	}
	if c.redirect != "" {
		http.Redirect(c.W, c.R, c.redirect, http.StatusSeeOther)
		return
	}
	if c.W.Header().Get("Content-Type") == "" {
		c.W.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	c.W.WriteHeader(c.status)
	c.W.Write(c.body.Bytes())
}

// Arg = argumen method ke-i dari URL.
func (c *Context) Arg(i int) string {
	if i < len(c.Args) {
		return c.Args[i]
	}
	return ""
}

// Check menghentikan request dengan 500 bila err (seperti db_debug).
func (c *Context) Check(err error) {
	if err != nil {
		panic(err)
	}
}

func (c *Context) Post(k string) string { return c.R.PostFormValue(k) }
func (c *Context) Get(k string) string  { return c.R.URL.Query().Get(k) }
func (c *Context) IsPost() bool         { return c.R.Method == "POST" }

func (c *Context) IPAddress() string {
	if c.App.TrustProxy {
		parts := strings.Split(c.R.Header.Get("X-Forwarded-For"), ",")
		if ip := net.ParseIP(strings.TrimSpace(parts[len(parts)-1])); ip != nil {
			return ip.String()
		}
	}
	h, _, err := net.SplitHostPort(c.R.RemoteAddr)
	if err != nil {
		return c.R.RemoteAddr
	}
	return h
}

func (c *Context) SiteURL(p string) string {
	return strings.TrimRight(c.App.BaseURL, "/") + "/" + strings.TrimLeft(p, "/")
}
func (c *Context) Redirect(p string) { c.redirect = c.SiteURL(p) }
func (c *Context) Status(code int)   { c.status = code }
func (c *Context) Write(s string)    { c.body.WriteString(s) }
func (c *Context) JSON(code int, v any) {
	c.status = code
	c.W.Header().Set("Content-Type", "application/json")
	c.Check(json.NewEncoder(&c.body).Encode(v))
}

func (c *Context) Abort(code int, msg string) {
	c.body.Reset()
	c.status, c.redirect = code, ""
	if strings.Contains(c.R.Header.Get("Accept"), "application/json") {
		c.JSON(code, map[string]string{"error": msg})
		return
	}
	c.body.WriteString("<!doctype html><h1>" + http.StatusText(code) + "</h1><p>" + template.HTMLEscapeString(msg) + "</p>")
}

func (c *Context) CSRFToken() string {
	t := c.Session.Userdata("_csrf")
	if t == "" {
		t = session.Token()
		c.Session.SetUserdata("_csrf", t)
	}
	return t
}

// View = $this->load->view() di dalam layout. Output otomatis di-escape.
func (c *Context) View(name string, data map[string]any) {
	if data == nil {
		data = map[string]any{}
	}
	for k, v := range c.Data {
		if _, ok := data[k]; !ok {
			data[k] = v
		}
	}
	if c.App.Shared != nil {
		for k, v := range c.App.Shared(c) {
			data[k] = v
		}
	}
	data["CSRF"] = c.CSRFToken()
	data["Success"] = c.Session.Flashdata("success")
	data["Error_flash"] = c.Session.Flashdata("error")
	funcs := template.FuncMap{"site_url": c.SiteURL, "date": func(t time.Time) string { return t.Format("02-01-2006") }}
	for k, v := range helpers.FuncMap() {
		funcs[k] = v
	}
	file := filepath.Join(c.App.ViewPath, filepath.Clean("/"+name)+".html")
	if _, err := os.Stat(file); err != nil {
		panic("view tidak ditemukan: " + name)
	}
	t, err := template.New("main.html").Funcs(funcs).ParseFiles(filepath.Join(c.App.ViewPath, "layouts", "main.html"), file)
	c.Check(err)
	c.Check(t.ExecuteTemplate(&c.body, "main.html", data))
}
