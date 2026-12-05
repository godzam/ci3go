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
	"github.com/godzam/ci3go/system/cache"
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
	for _, n := range []string{"users", "roles", "role_permissions", "login_locks", "audit_logs", "ci3go_store"} {
		must(t, db.DropTable(n))
	}
	must(t, application.Migrate(db))
	must(t, application.Migrate(db))
	must(t, application.CreateUser(db, "Admin <b>", "admin@x.id", "rahasia123", "super_admin"))
	store, err := session.NewDBStore(db)
	must(t, err)
	a := core.New()
	a.DB, a.ViewPath = db, "views"
	a.Sessions = &session.Manager{Store: store, Cookie: "s", TTL: time.Hour}
	application.Register(a)
	return a, db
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
	expect(code, 200, body, "Halo, Admin &lt;b&gt;")
	csrf := token(body)
	for _, p := range []string{"/admin/users?q=ADMIN", "/admin/roles", "/admin/roles/edit/2", "/admin/audit", "/admin/security"} {
		code, b = do("GET", p, nil)
		expect(code, 200, b, "<h1>")
	}
	code, b = do("POST", "/admin/roles/edit/3", url.Values{"csrf_token": {csrf}, "permission": {"audit.view"}})
	expect(code, 200, b, "Izin disimpan")
	code, b = do("GET", "/tidak/ada", nil)
	expect(code, 404, b, "tidak ditemukan")
	code, body = do("POST", "/logout", url.Values{"csrf_token": {csrf}})
	expect(code, 200, body, "Masuk")

	code, body = do("GET", "/register", nil)
	code, body = do("POST", "/register", url.Values{"csrf_token": {token(body)}, "name": {"Budi"}, "email": {"budi@x.id"}, "password": {"password99"}, "password_confirm": {"password99"}})
	expect(code, 200, body, "Akun dibuat")
	t2 := token(body)
	code, body = do("POST", "/login", url.Values{"csrf_token": {t2}, "email": {"budi@x.id"}, "password": {"password99"}})
	expect(code, 200, body, "Halo, Budi")
	t3 := token(body)
	code, b = do("GET", "/admin/users", nil)
	expect(code, 403, b, "izin")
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
	_ = cache.Dummy{}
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
