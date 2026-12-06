// Package apptest = bantuan untuk menguji modul lewat HTTP sungguhan: aplikasi
// utuh dengan database SQLite sementara, pengguna super admin, dan "browser"
// bercookie yang mengurus token CSRF.
//
//	env := apptest.New(t)
//	b := env.Browser()
//	b.Login("admin@example.test", "rahasia123")
//	b.Want("GET", "/admin/buku", nil, 200, "Buku")
//
// Untuk MySQL/PostgreSQL isi TEST_DB_DRIVER dan TEST_DB_DSN (database KOSONG
// khusus tes).
package apptest

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/application/modules"
	"github.com/godzam/ci3go/system/core"
	"github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/session"
)

// Admin = pengguna super admin yang dibuat New.
const (
	AdminEmail    = "admin@example.test"
	AdminPassword = "rahasia123"
)

// coreTables dibuang sebelum tes agar database eksternal mulai bersih.
var coreTables = []string{"users", "roles", "role_permissions", "login_locks", "audit_logs", "ci3go_store", "settings", "crud_modules",
	"ci_sessions", "user_tokens", "menus", "pages", "migrations"}

type Env struct {
	T   *testing.T
	App *core.App
	DB  *database.DB
	URL string
}

// New menjalankan seluruh modul terdaftar (modules.All) di server uji.
// dropTables = tabel milik modul yang ikut dibuang sebelum tes dimulai.
func New(t *testing.T, dropTables ...string) *Env {
	t.Helper()
	modules.Register()
	driver, dsn := os.Getenv("TEST_DB_DRIVER"), os.Getenv("TEST_DB_DSN")
	if driver == "" {
		driver, dsn = "sqlite3", t.TempDir()+"/t.db"
	}
	d, err := database.Open(driver, dsn)
	must(t, err)
	t.Cleanup(func() { d.Close() })
	for _, n := range append(append([]string{}, coreTables...), dropTables...) {
		must(t, d.DropTable(n))
	}
	must(t, application.Migrate(d))
	must(t, application.CreateUser(d, "Admin", AdminEmail, AdminPassword, "super_admin"))
	store, err := session.NewDBStore(d)
	must(t, err)
	a := core.New()
	a.DB, a.AssetPath, a.UploadPath = d, "assets", t.TempDir()
	a.ViewPath = t.TempDir() // tidak ada penimpa view di disk
	a.Sessions = &session.Manager{Store: store, Cookie: "s", TTL: time.Hour}
	application.Register(a)
	srv := httptest.NewServer(a)
	t.Cleanup(srv.Close)
	a.BaseURL = srv.URL
	return &Env{T: t, App: a, DB: d, URL: srv.URL}
}

// Browser = satu pengunjung dengan cookie sendiri.
type Browser struct {
	T    *testing.T
	URL  string
	Last *http.Response
	cl   *http.Client
}

func (e *Env) Browser() *Browser {
	jar, _ := cookiejar.New(nil)
	return &Browser{T: e.T, URL: e.URL, cl: &http.Client{Jar: jar}}
}

// Do mengirim satu request (form di-encode sebagai urlencoded).
func (b *Browser) Do(method, path string, form url.Values) (int, string) {
	b.T.Helper()
	req, _ := http.NewRequest(method, b.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return b.send(req)
}

// DoRaw mengirim body apa adanya (mis. multipart untuk unggahan).
func (b *Browser) DoRaw(method, path, contentType string, body io.Reader) (int, string) {
	b.T.Helper()
	req, _ := http.NewRequest(method, b.URL+path, body)
	req.Header.Set("Content-Type", contentType)
	return b.send(req)
}

func (b *Browser) send(req *http.Request) (int, string) {
	res, err := b.cl.Do(req)
	must(b.T, err)
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	b.Last = res
	return res.StatusCode, string(body)
}

// Want gagal bila status atau isi halaman tidak sesuai.
func (b *Browser) Want(method, path string, form url.Values, status int, contains string) string {
	b.T.Helper()
	code, body := b.Do(method, path, form)
	if code != status || !strings.Contains(body, contains) {
		b.T.Fatalf("%s %s: dapat %d, mau %d (%q): %s", method, path, code, status, contains, body)
	}
	return body
}

var tokenRe = regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)

// Token mengambil token CSRF dari halaman page.
func (b *Browser) Token(page string) string {
	b.T.Helper()
	_, body := b.Do("GET", page, nil)
	m := tokenRe.FindStringSubmatch(body)
	if m == nil {
		b.T.Fatalf("tidak ada token di %s: %s", page, body)
	}
	return m[1]
}

// Post mengambil token dari page lalu mengirim form ke path.
func (b *Browser) Post(page, path string, form url.Values, status int, contains string) string {
	b.T.Helper()
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf_token", b.Token(page))
	return b.Want("POST", path, form, status, contains)
}

// Login masuk dengan akun yang sudah ada.
func (b *Browser) Login(email, password string) {
	b.T.Helper()
	b.Post("/login", "/login", url.Values{"email": {email}, "password": {password}}, 200, "Halo, ")
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// File = isi satu unggahan untuk PostMultipart.
type File struct {
	Name string
	Data []byte
}

// PNG = gambar PNG 2x2 yang sah, untuk menguji unggahan gambar.
func PNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for i := range 4 {
		img.Set(i%2, i/2, color.RGBA{R: uint8(60 * i), G: 120, B: 200, A: 255})
	}
	var b bytes.Buffer
	_ = png.Encode(&b, img)
	return b.Bytes()
}

// PostMultipart = Post untuk form dengan unggahan file.
func (b *Browser) PostMultipart(page, path string, form url.Values, files map[string]File, status int, contains string) string {
	b.T.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("csrf_token", b.Token(page))
	for k, vs := range form {
		for _, v := range vs {
			_ = w.WriteField(k, v)
		}
	}
	for field, f := range files {
		part, err := w.CreateFormFile(field, f.Name)
		must(b.T, err)
		_, err = part.Write(f.Data)
		must(b.T, err)
	}
	must(b.T, w.Close())
	code, body := b.DoRaw("POST", path, w.FormDataContentType(), &buf)
	if code != status || !strings.Contains(body, contains) {
		b.T.Fatalf("POST %s: dapat %d, mau %d (%q): %s", path, code, status, contains, body)
	}
	return body
}
