package application_test

import (
	"io"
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
	"github.com/godzam/ci3go/system/core"
	"github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/session"
)

// Default SQLite. Untuk MySQL/PostgreSQL: TEST_DB_DRIVER dan TEST_DB_DSN (database KOSONG khusus tes).
func setup(t *testing.T) (*core.App, *database.DB) {
	driver, dsn := os.Getenv("TEST_DB_DRIVER"), os.Getenv("TEST_DB_DSN")
	if driver == "" {
		driver, dsn = "sqlite3", t.TempDir()+"/t.db"
	}
	db, err := database.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	for _, n := range testTables {
		must(t, db.DropTable(n))
	}
	must(t, application.Migrate(db))
	must(t, application.Migrate(db))
	must(t, application.CreateUser(db, "Admin <b>", "admin@x.id", "rahasia123", "super_admin"))
	store, err := session.NewDBStore(db)
	must(t, err)
	a := core.New()
	a.DB, a.ViewPath, a.AssetPath, a.UploadPath = db, "views", "../assets", t.TempDir()
	a.Sessions = &session.Manager{Store: store, Cookie: "s", TTL: time.Hour}
	application.Register(a)
	return a, db
}

var testTables = []string{"users", "roles", "role_permissions", "login_locks", "audit_logs", "ci3go_store", "settings", "crud_modules",
	"buku", "ci_sessions", "user_tokens", "menus", "pages", "migrations"}

// browser = satu pengunjung dengan cookie sendiri.
type browser struct {
	t    *testing.T
	url  string
	cl   *http.Client
	last *http.Response
}

func newBrowser(t *testing.T, base string) *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{t: t, url: base, cl: &http.Client{Jar: jar}}
}

func (b *browser) do(method, path string, form url.Values) (int, string) {
	b.t.Helper()
	req, _ := http.NewRequest(method, b.url+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := b.cl.Do(req)
	must(b.t, err)
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	b.last = res
	return res.StatusCode, string(body)
}

func (b *browser) want(method, path string, form url.Values, status int, contains string) string {
	b.t.Helper()
	code, body := b.do(method, path, form)
	if code != status || !strings.Contains(body, contains) {
		b.t.Fatalf("%s %s: dapat %d, mau %d (%q): %s", method, path, code, status, contains, body)
	}
	return body
}

// post mengambil token dari halaman page lalu mengirim form.
func (b *browser) post(page, path string, form url.Values, status int, contains string) string {
	b.t.Helper()
	_, body := b.do("GET", page, nil)
	m := tokenRe.FindStringSubmatch(body)
	if m == nil {
		b.t.Fatalf("tidak ada token di %s: %s", page, body)
	}
	if form == nil {
		form = url.Values{}
	}
	form.Set("csrf_token", m[1])
	return b.want("POST", path, form, status, contains)
}

func (b *browser) login(email, password string) {
	b.t.Helper()
	b.post("/login", "/login", url.Values{"email": {email}, "password": {password}}, 200, "Halo, ")
}

func serve(t *testing.T) (*core.App, *database.DB, string) {
	a, db := setup(t)
	srv := httptest.NewServer(a)
	t.Cleanup(srv.Close)
	a.BaseURL = srv.URL
	return a, db, srv.URL
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

var tokenRe = regexp.MustCompile(`name="csrf_token" value="([^"]+)"`)

func TestFlow(t *testing.T) {
	a, db := setup(t)
	srv := httptest.NewServer(a)
	defer srv.Close()
	a.BaseURL = srv.URL
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	do := func(method, path string, form url.Values) (int, string) {
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := cl.Do(req)
		must(t, err)
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}
	token := func(body string) string {
		m := tokenRe.FindStringSubmatch(body)
		if m == nil {
			t.Fatalf("tidak ada token: %s", body)
		}
		return m[1]
	}
	expect := func(code, want int, body, contains string) {
		t.Helper()
		if code != want || !strings.Contains(body, contains) {
			t.Fatalf("dapat %d, mau %d (%q): %s", code, want, contains, body)
		}
	}
	code, body := do("GET", "/admin/users", nil)
	expect(code, 200, body, "Masuk")
	code, b := do("POST", "/login", url.Values{"email": {"admin@x.id"}, "password": {"rahasia123"}})
	expect(code, 403, b, "CSRF")
	code, body = do("POST", "/login", url.Values{"csrf_token": {token(body)}, "email": {"admin@x.id"}, "password": {"rahasia123"}})
	expect(code, 200, body, "<h1>Pengguna</h1>") // kembali ke halaman yang diminta sebelum login
	code, body = do("GET", "/dashboard", nil)
	expect(code, 200, body, "Halo, Admin &lt;b&gt;")
	csrf := token(body)
	for _, p := range []string{"/admin/users?q=ADMIN&sort=email&dir=asc", "/admin/roles", "/admin/roles/edit/2", "/admin/roles/create", "/admin/audit", "/admin/audit/1", "/admin/security", "/admin/settings"} {
		code, b = do("GET", p, nil)
		expect(code, 200, b, "<h1>")
	}
	code, b = do("POST", "/admin/roles/edit/3", url.Values{"csrf_token": {csrf}, "name": {"User"}, "permission": {"audit.view"}})
	expect(code, 200, b, "Role disimpan")
	code, b = do("GET", "/tidak/ada", nil)
	expect(code, 404, b, "tidak ditemukan")
	settings := url.Values{"csrf_token": {csrf}, "app_name": {"Sekolah <x>"}, "theme_primary": {"#112233"}, "theme_mode": {"dark"},
		"lock_max_attempts": {"5"}, "lock_minutes": {"60"}, "lock_strikes": {"3"}, "lock_long_hours": {"24"}}
	code, b = do("POST", "/admin/settings", settings)
	expect(code, 200, b, "Sekolah &lt;x&gt;")
	expect(code, 200, b, "#112233")
	settings.Set("theme_primary", "red;}body{")
	code, b = do("POST", "/admin/settings", settings)
	expect(code, 422, b, "tidak valid")

	gen := url.Values{"csrf_token": {csrf}, "slug": {"buku"}, "title": {"Buku"}, "csv": {"on"},
		"name0": {"judul"}, "type0": {"text"}, "required0": {"on"}, "unique0": {"on"}, "list0": {"on"},
		"name1": {"harga"}, "type1": {"number"}, "list1": {"on"},
		"name2": {"terbit"}, "type2": {"date"}, "list2": {"on"},
		"name3": {"genre"}, "type3": {"multiselect"}, "options3": {"Fiksi, Sains"}, "list3": {"on"},
		"name4": {"rak"}, "type4": {"select"}, "options4": {"A,B"}, "list4": {"on"}}
	code, b = do("GET", "/admin/generator", nil)
	expect(code, 200, b, "CRUD generator")
	code, b = do("POST", "/admin/generator", gen)
	expect(code, 200, b, "Modul dibuat")
	code, b = do("POST", "/admin/generator", gen)
	expect(code, 422, b, "tidak valid")
	rec := url.Values{"csrf_token": {csrf}, "judul": {"=1+1"}, "harga": {"12.5"}, "terbit": {"2026-01-31"}, "genre": {"Fiksi", "Sains"}, "rak": {"A"}}
	code, b = do("GET", "/admin/c/buku/form", nil)
	expect(code, 200, b, "judul")
	code, b = do("POST", "/admin/c/buku/form", rec)
	expect(code, 200, b, "Data disimpan")
	expect(code, 200, b, "2026-01-31")
	expect(code, 200, b, "Fiksi, Sains")
	code, b = do("POST", "/admin/c/buku/form", rec)
	expect(code, 422, b, "sudah dipakai")
	code, b = do("GET", "/admin/c/buku/form/1", nil)
	expect(code, 200, b, "checked")
	rec.Set("rak", "Z")
	code, b = do("POST", "/admin/c/buku/form/1", rec)
	expect(code, 422, b, "bukan pilihan")
	code, b = do("GET", "/admin/c/buku?q=1", nil)
	expect(code, 200, b, "=1&#43;1")
	code, b = do("GET", "/admin/c/buku/export", nil)
	expect(code, 200, b, "'=1+1")
	code, b = do("GET", "/admin/roles/edit/2", nil)
	expect(code, 200, b, "buku.delete")
	code, b = do("POST", "/admin/c/buku/delete/1", url.Values{"csrf_token": {csrf}})
	expect(code, 200, b, "Buku")
	code, b = do("POST", "/admin/generator/delete/buku", url.Values{"csrf_token": {csrf}, "confirm": {"salah"}})
	expect(code, 422, b, "konfirmasi")
	code, b = do("POST", "/admin/generator/delete/buku", url.Values{"csrf_token": {csrf}, "confirm": {"buku"}})
	expect(code, 200, b, "CRUD generator")
	code, b = do("GET", "/example", nil)
	expect(code, 200, b, "HMVC")

	code, body = do("POST", "/logout", url.Values{"csrf_token": {csrf}})
	expect(code, 200, body, "Masuk")

	code, body = do("GET", "/register", nil)
	code, body = do("POST", "/register", url.Values{"csrf_token": {token(body)}, "name": {"Budi"}, "email": {"budi@x.id"}, "password": {"password99"}, "password_confirm": {"password99"}})
	expect(code, 200, body, "Halo, Budi")
	t3 := token(body)
	code, b = do("GET", "/admin/users", nil)
	expect(code, 403, b, "izin")
	for _, p := range []string{"/admin/settings", "/admin/generator"} {
		code, b = do("GET", p, nil)
		expect(code, 403, b, "Forbidden")
	}
	code, b = do("GET", "/admin/audit", nil)
	expect(code, 200, b, "Audit log")
	code, body = do("POST", "/logout", url.Values{"csrf_token": {t3}})
	t4 := token(body)
	for i := 0; i < 5; i++ {
		code, b = do("POST", "/login", url.Values{"csrf_token": {t4}, "email": {"admin@x.id"}, "password": {"salah"}})
		expect(code, 401, b, "salah")
	}
	code, b = do("POST", "/login", url.Values{"csrf_token": {t4}, "email": {"admin@x.id"}, "password": {"rahasia123"}})
	expect(code, 429, b, "Terlalu banyak")
	n, err := db.New().CountAllResults("login_locks")
	must(t, err)
	if n < 2 {
		t.Fatal("lock tidak tersimpan")
	}
}

func TestGateway(t *testing.T) {
	a, _ := setup(t)
	php := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "PHP:"+r.URL.Path) }))
	defer php.Close()
	must(t, a.LegacyPHP(php.URL))
	a.GoPaths = []string{"health"}
	for path, want := range map[string]string{"/": "PHP:/", "/login": "PHP:/login", "/laporan/x": "PHP:/laporan/x", "/health": `"status":"ok"`} {
		w := httptest.NewRecorder()
		a.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if !strings.Contains(w.Body.String(), want) {
			t.Fatalf("%s: %s", path, w.Body.String())
		}
	}
}

func TestLockPolicy(t *testing.T) {
	s, now := application.LockState{}, time.Now()
	for block := 1; block <= 3; block++ {
		for i := 0; i < 5; i++ {
			s = s.AfterFailure(now)
		}
		want := time.Hour
		if block == 3 {
			want = 24 * time.Hour
		}
		if s.Strikes != block || s.LockedUntil.Sub(now) != want {
			t.Fatalf("blok %d: %+v", block, s)
		}
		now = s.LockedUntil.Add(time.Second)
	}
}
