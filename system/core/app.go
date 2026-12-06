// Package core = system/core CI3: router HMVC, controller, input, output, loader.
package core

import (
	"bytes"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path"
	"regexp"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godzam/ci3go/system/cache"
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
	ViewPath    string // folder di disk yang menimpa view bawaan modul (seperti tema)
	views       map[string]fs.FS
	Production  bool
	TrustProxy  bool
	MaxBody     int64
	controllers map[string]Methods
	routes      []route
	hooks       []func(c *Context) bool
	late        atomic.Pointer[database.DB]
	fallback    http.Handler
	// GoPaths: saat LegacyPHP aktif, hanya awalan URL ini yang ditangani Go.
	GoPaths []string
	// Shared = data yang tersedia di semua view.
	Shared func(c *Context) map[string]any
	// ErrorPage menggantikan halaman error bawaan (404, 403, ...). Return false untuk memakai bawaan.
	ErrorPage func(c *Context, code int, message string) bool
	// AssetPath dilayani di /go-assets/, UploadPath di /uploads/.
	AssetPath, UploadPath string
	Cache                 cache.Store // $this->cache
	Funcs                 template.FuncMap
	cache                 sync.Map
	CSRFExclude           []string // = csrf_exclude_uris, mis. "api/*"
	mounts                []mount
}

func New() *App {
	return &App{Cache: cache.NewMemory(), ViewPath: "application/views", views: map[string]fs.FS{}, AssetPath: "assets", UploadPath: "uploads", MaxBody: 55 << 20,
		controllers: map[string]Methods{}, Funcs: template.FuncMap{}}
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

func (a *App) resolve(verb, uri string) (Handler, []string) {
	if uri != "" {
		for _, r := range a.routes {
			if r.verb != "" && r.verb != verb {
				continue
			}
			if m := r.re.FindStringSubmatchIndex(uri); m != nil {
				uri = string(r.re.ExpandString(nil, r.target, uri, m))
				break
			}
		}
	} else {
		for _, r := range a.routes {
			if r.re.String() == "^(?:default_controller)$" {
				uri = r.target
			}
		}
	}
	if uri == "" {
		return nil, nil
	}
	s := strings.Split(uri, "/")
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

func (a *App) ownedByGo(uri string) bool {
	for _, p := range a.GoPaths {
		p = strings.Trim(strings.TrimSpace(p), "/")
		if p == "*" || (p != "" && (uri == p || strings.HasPrefix(uri, p+"/"))) {
			return true
		}
	}
	return false
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if a.serveStatic(w, r) {
		return
	}
	started := time.Now()
	uri := strings.Trim(r.URL.Path, "/")
	if m := a.mounted(uri); m != nil {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		m.ServeHTTP(w, r)
		return
	}
	h, args := a.resolve(r.Method, uri)
	if a.fallback != nil && !a.ownedByGo(uri) {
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
	head.Set("Permissions-Policy", "geolocation=(), microphone=(), camera=()")
	r.Body = http.MaxBytesReader(w, r.Body, a.MaxBody)
	c := &Context{App: a, W: w, R: r, Args: args, status: 200, Path: uri, Started: started}
	if d := a.Database(); d != nil {
		c.DB = d.WithContext(r.Context())
		if !a.Production {
			c.DB = c.DB.WithLogger(func(q string, d time.Duration) { c.Queries = append(c.Queries, QueryLog{q, d}) })
		}
	}
	c.Session = a.Sessions.Start(r)
	defer func() {
		if p := recover(); p != nil {
			log.Printf("panic %s %s: %v\n%s", r.Method, r.URL.Path, p, debug.Stack())
			c.body.Reset()
			c.status, c.redirect, c.stream = 500, "", nil
			c.W.Header().Del("Content-Disposition")
			c.W.Header().Set("Content-Type", "text/html; charset=utf-8")
			c.body.WriteString("<!doctype html><meta name=viewport content='width=device-width'><h1>500</h1><p>Terjadi kesalahan pada server.</p>")
			if !a.Production {
				c.body.WriteString("<pre style='white-space:pre-wrap'>" + template.HTMLEscapeString(toString(p)+"\n\n"+string(debug.Stack())) + "</pre>")
			}
		}
		c.flush()
	}()
	defer func() {
		if r.MultipartForm != nil {
			if err := r.MultipartForm.RemoveAll(); err != nil {
				log.Printf("hapus file sementara: %v", err)
			}
		}
	}()
	if h == nil {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" && !a.csrfExcluded(uri) {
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

// serveStatic melayani aset aplikasi dan file unggahan. Daftar folder dan dotfile ditolak.
func (a *App) serveStatic(w http.ResponseWriter, r *http.Request) bool {
	var root, rel string
	upload := false
	if p, ok := strings.CutPrefix(r.URL.Path, "/go-assets/"); ok {
		root, rel = a.AssetPath, p
	} else if p, ok := strings.CutPrefix(r.URL.Path, "/uploads/"); ok {
		root, rel, upload = a.UploadPath, p, true
	} else {
		return false
	}
	clean := strings.TrimPrefix(path.Clean("/"+rel), "/")
	if r.Method != "GET" && r.Method != "HEAD" {
		return false
	}
	var info os.FileInfo
	var f *os.File
	if !strings.Contains("/"+clean, "/.") && !strings.Contains(clean, `\`) && clean != "" {
		if dir, err := os.OpenRoot(root); err == nil {
			f, err = dir.Open(clean)
			dir.Close()
			if err == nil {
				defer f.Close()
				info, err = f.Stat()
				if err != nil {
					info = nil
				}
			}
		}
	}
	if info == nil || !info.Mode().IsRegular() {
		if upload && a.fallback != nil {
			return false // mungkin file milik aplikasi PHP
		}
		http.NotFound(w, r)
		return true
	}
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	if upload {
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; sandbox")
		switch strings.ToLower(path.Ext(clean)) {
		case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		default:
			h.Set("Content-Disposition", "attachment")
			h.Set("Content-Type", "application/octet-stream")
		}
	} else {
		h.Set("Cache-Control", "public, max-age=3600")
	}
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
	return true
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

type QueryLog struct {
	SQL  string
	Time time.Duration
}

// Context menggantikan "super object" $this di CI3, satu per request.
type Context struct {
	App      *App
	W        http.ResponseWriter
	R        *http.Request
	DB       *database.DB
	Session  *session.Session
	Args     []string
	Path     string
	Layout   string // admin | auth | public
	Data     map[string]any
	Queries  []QueryLog
	Started  time.Time
	Cache    map[string]any // cache per request
	CSPExtra string         // origin tambahan untuk script/frame (mis. Turnstile)
	body     bytes.Buffer
	stream   func(io.Writer) error
	status   int
	redirect string
}

func (c *Context) flush() {
	if err := c.Session.Save(c.W); err != nil {
		log.Printf("session: %v", err)
		http.Error(c.W, "session error", 500)
		return
	}
	if c.W.Header().Get("Content-Security-Policy") == "" {
		extra, widget := "", ""
		if c.CSPExtra != "" {
			extra = " " + c.CSPExtra
			widget = "; frame-src " + c.CSPExtra + "; connect-src 'self' " + c.CSPExtra
		}
		c.W.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'"+extra+
			"; style-src 'self' 'unsafe-inline'; img-src 'self' data: https:; frame-ancestors 'self'; base-uri 'self'"+widget)
	}
	if c.redirect != "" {
		http.Redirect(c.W, c.R, c.redirect, http.StatusSeeOther)
		return
	}
	if c.W.Header().Get("Content-Type") == "" {
		c.W.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	c.W.WriteHeader(c.status)
	if c.stream != nil {
		if err := c.stream(c.W); err != nil {
			log.Printf("kirim aliran %s: %v", c.R.URL.Path, err)
		}
		return
	}
	if _, err := c.W.Write(c.body.Bytes()); err != nil {
		log.Printf("kirim respons: %v", err)
	}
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
	c.status, c.redirect, c.stream = code, "", nil
	if strings.Contains(c.R.Header.Get("Accept"), "application/json") {
		c.JSON(code, map[string]string{"error": msg})
		return
	}
	if c.App.ErrorPage != nil && c.App.ErrorPage(c, code, msg) {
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

// AddViews mendaftarkan view milik sebuah modul. prefix "" = view induk
// (layouts/ dan errors/); selain itu c.View("prefix/nama") membaca nama.html
// dari fsys. File di ViewPath (disk) menimpa yang terdaftar.
func (a *App) AddViews(prefix string, fsys fs.FS) { a.views[prefix] = fsys }

func (a *App) readView(name string) ([]byte, error) {
	name = strings.TrimPrefix(path.Clean("/"+name), "/") + ".html"
	if root, err := os.OpenRoot(a.ViewPath); err == nil {
		b, err := root.ReadFile(name)
		root.Close()
		if err == nil {
			return b, nil
		}
	}
	if prefix, rest, ok := strings.Cut(name, "/"); ok {
		if fsys, ok := a.views[prefix]; ok {
			return fs.ReadFile(fsys, rest)
		}
	}
	if fsys, ok := a.views[""]; ok {
		return fs.ReadFile(fsys, name)
	}
	return nil, fs.ErrNotExist
}

func (a *App) template(layout, name string) (*template.Template, error) {
	key := layout + "|" + name
	if a.Production {
		if t, ok := a.cache.Load(key); ok {
			return t.(*template.Template), nil
		}
	}
	body, err := a.readView(name)
	if err != nil {
		return nil, errors.New("view tidak ditemukan: " + name)
	}
	funcs := template.FuncMap{
		"site_url": func(p string) string { return strings.TrimRight(a.BaseURL, "/") + "/" + strings.TrimLeft(p, "/") },
		"asset":    func(p string) string { return strings.TrimRight(a.BaseURL, "/") + "/go-assets/" + p },
		"safe":     func(s string) template.HTML { return template.HTML(s) }, // hanya untuk HTML yang sudah disanitasi
	}
	funcs["date"] = func(v any) string {
		s := (database.Row{"v": v}).String("v") // time.Time maupun teks dari database
		if s == "" {
			return "-"
		}
		if len(s) >= 19 && s[10] == 'T' {
			s = s[:10] + " " + s[11:19]
		}
		return s
	}
	funcs["str"] = func(v any) string { return database.Row{"v": v}.String("v") }
	funcs["initial"] = func(v any) string {
		for _, r := range (database.Row{"v": v}).String("v") {
			return strings.ToUpper(string(r))
		}
		return "?"
	}
	funcs["slug"] = func(s string) string { return helpers.URLTitle(s, "-") }
	for k, v := range helpers.FuncMap() {
		funcs[k] = v
	}
	for k, v := range a.Funcs {
		funcs[k] = v
	}
	t := template.New(layout + ".html").Funcs(funcs)
	for _, part := range []struct{ name, view string }{{layout + ".html", "layouts/" + layout}, {"partials.html", "layouts/partials"}, {"view", name}} {
		src := body
		if part.view != name {
			if src, err = a.readView(part.view); err != nil {
				return nil, errors.New("view tidak ditemukan: " + part.view)
			}
		}
		nt := t
		if part.name != layout+".html" {
			nt = t.New(part.name)
		}
		if _, err := nt.Parse(string(src)); err != nil {
			return nil, err
		}
	}
	if a.Production {
		a.cache.Store(key, t)
	}
	return t, nil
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
	layout := c.Layout
	if layout == "" {
		layout = "admin"
	}
	data["CSRF"] = c.CSRFToken()
	data["Path"] = c.Path
	for k, name := range map[string]string{"Success": "success", "ErrorFlash": "error"} {
		if _, ok := data[k]; !ok {
			data[k] = c.Session.Flashdata(name)
		}
	}
	if c.App.Shared != nil {
		for k, v := range c.App.Shared(c) {
			if _, ok := data[k]; !ok {
				data[k] = v
			}
		}
	}
	t, err := c.App.template(layout, name)
	c.Check(err)
	var out bytes.Buffer
	c.Check(t.ExecuteTemplate(&out, layout+".html", data))
	c.body.Write(out.Bytes())
}

// Header = $this->output->set_header().
func (c *Context) Header(k, v string) { c.W.Header().Set(k, v) }

// RedirectURL mengalihkan ke alamat lengkap (mis. layanan luar).
func (c *Context) RedirectURL(u string) { c.redirect = u }

// PostAll = semua nilai field (checkbox, multiselect).
func (c *Context) PostAll(k string) []string {
	c.R.PostFormValue(k) // memastikan form sudah diurai
	return c.R.PostForm[k]
}

// Stream mengirim respons besar (mis. export) langsung ke klien setelah header,
// tanpa ditampung di memori. fn dipanggil sesudah handler selesai.
func (c *Context) Stream(fn func(io.Writer) error) { c.stream = fn }

// Database mengembalikan koneksi yang dipakai request baru.
func (a *App) Database() *database.DB {
	if d := a.late.Load(); d != nil {
		return d
	}
	return a.DB
}

// SetDatabase memasang koneksi saat server sudah jalan (dipakai installer).
func (a *App) SetDatabase(d *database.DB) { a.late.Store(d) }
