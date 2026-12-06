package application_test

import (
	"bytes"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/application/modules/install"
	"github.com/godzam/ci3go/system/cache"
	"github.com/godzam/ci3go/system/core"
	"github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/session"
)

func bareApp(t *testing.T) (*core.App, string) {
	a := core.New()
	a.ViewPath, a.AssetPath, a.UploadPath = "views", "../assets", t.TempDir()
	a.Sessions = &session.Manager{Store: cache.NewMemory(), Cookie: "s", TTL: time.Hour}
	application.Register(a)
	srv := httptest.NewServer(a)
	t.Cleanup(srv.Close)
	a.BaseURL = srv.URL
	return a, srv.URL
}

// Installer dari kondisi tanpa konfigurasi sama sekali (SQLite).
func TestInstallWithoutDatabase(t *testing.T) {
	a, base := bareApp(t)
	dir := t.TempDir()
	t.Chdir(dir)
	a.ViewPath, a.AssetPath = abs(t, "views"), abs(t, "../assets")
	old := install.EnvFile
	install.EnvFile = filepath.Join(dir, ".env")
	t.Cleanup(func() { install.EnvFile = old })
	must(t, os.WriteFile(install.EnvFile, []byte("# komentar\nBASE_URL=x\nDB_DSN=lama\n"), 0o600))

	v := newBrowser(t, base)
	v.want("GET", "/login", nil, 200, "Pasang aplikasi")
	v.want("GET", "/health", nil, 200, "ok")
	v.want("GET", "/health/ready", nil, 503, `"status":"error"`)
	form := url.Values{"db_driver": {"sqlite3"}, "db_name": {"../jahat.db"}, "app_name": {"Sekolah Kita"}, "admin_name": {"Admin"},
		"admin_email": {"admin@x.id"}, "admin_password": {"rahasia123"}, "admin_password_confirm": {"beda12345"}}
	v.post("/install", "/install", form, 422, "Kedua password tidak sama")
	form.Set("admin_password_confirm", "rahasia123")
	v.post("/install", "/install", form, 422, "Isi nama file")
	form.Set("db_name", "baru.db")
	v.post("/install", "/install", form, 200, "Halo, Admin")
	if a.Database() == nil {
		t.Fatal("database belum dipasang")
	}
	t.Cleanup(func() { must(t, a.Database().Close()) })
	env, err := os.ReadFile(install.EnvFile)
	must(t, err)
	if string(env) != "# komentar\nBASE_URL=x\nDB_DSN=baru.db\nDB_DRIVER=sqlite3\n" {
		t.Fatalf(".env: %q", env)
	}
	v.want("GET", "/health/ready", nil, 200, "ok")
	v.want("GET", "/dashboard", nil, 200, "Sekolah Kita")
	v.want("GET", "/install", nil, 200, "Halo, Admin") // sudah terpasang: dialihkan
	other := newBrowser(t, base)
	other.want("GET", "/install", nil, 200, "Masuk")
}

func abs(t *testing.T, rel string) string {
	// ViewPath dihitung dari folder paket, bukan folder sementara.
	p, err := filepath.Abs(filepath.Join(packageDir, rel))
	must(t, err)
	return p
}

var packageDir, _ = os.Getwd()

// Database sudah tersambung tetapi masih kosong.
func TestInstallEmptyDatabaseAndDisabled(t *testing.T) {
	a, db := setup(t)
	for _, table := range testTables {
		must(t, db.DropTable(table))
	}
	_, err := session.NewDBStore(db) // tabel session ikut terhapus
	must(t, err)
	srv := httptest.NewServer(a)
	t.Cleanup(srv.Close)
	a.BaseURL = srv.URL
	a.Production = true
	v := newBrowser(t, srv.URL)
	v.want("GET", "/install", nil, 404, "")
	a.Production = false
	body := v.want("GET", "/register", nil, 200, "Pasang aplikasi")
	if strings.Contains(body, `name="db_host"`) {
		t.Fatal("form database tidak perlu bila sudah tersambung")
	}
	v.post("/install", "/install", url.Values{"app_name": {"Uji"}, "admin_name": {"Admin"}, "admin_email": {"admin@x.id"},
		"admin_password": {"rahasia123"}, "admin_password_confirm": {"rahasia123"}}, 200, "Halo, Admin")
	n, err := db.Where("action", "install").CountAllResults("audit_logs")
	must(t, err)
	if n != 1 {
		t.Fatalf("audit install: %d", n)
	}
}

// Installer membuat database MySQL/PostgreSQL yang belum ada.
func TestInstallCreatesDatabase(t *testing.T) {
	driver, host := os.Getenv("TEST_DB_DRIVER"), os.Getenv("TEST_DB_SERVER") // host:port user password
	if driver == "mysqli" {
		driver = "mysql"
	}
	parts := strings.Split(host, " ")
	if (driver != "mysql" && driver != "postgre") || len(parts) < 3 {
		t.Skip("butuh TEST_DB_SERVER=\"host:port user password\"")
	}
	a, base := bareApp(t)
	old := install.EnvFile
	install.EnvFile = filepath.Join(t.TempDir(), ".env")
	t.Cleanup(func() { install.EnvFile = old })
	h, port, _ := strings.Cut(parts[0], ":")
	choice := map[string]string{"mysql": "mysqli", "postgre": "postgre"}[driver]
	v := newBrowser(t, base)
	v.post("/install", "/install", url.Values{"db_driver": {choice}, "db_host": {h}, "db_port": {port}, "db_user": {parts[1]}, "db_pass": {parts[2]},
		"db_name": {"ci3go_pasang"}, "app_name": {"Uji"}, "admin_name": {"Admin"}, "admin_email": {"admin@x.id"},
		"admin_password": {"rahasia123"}, "admin_password_confirm": {"rahasia123"}}, 200, "Database ci3go_pasang dibuat")
	d := a.Database()
	_, err := d.Exec("DROP TABLE IF EXISTS users")
	must(t, err)
	must(t, d.Close())
	env, err := os.ReadFile(install.EnvFile)
	must(t, err)
	admin, err := database.Open(os.Getenv("TEST_DB_DRIVER"), os.Getenv("TEST_DB_DSN"))
	must(t, err)
	defer admin.Close()
	_, err = admin.Exec("DROP DATABASE ci3go_pasang")
	must(t, err)
	if !strings.Contains(string(env), "DB_DRIVER="+choice) {
		t.Fatalf(".env: %s", env)
	}
}

func TestConsole(t *testing.T) {
	_, db := setup(t)
	run := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := application.Console(db, "http://x.id/", args, &out)
		return out.String(), err
	}
	ok := func(want string, args ...string) {
		t.Helper()
		out, err := run(args...)
		must(t, err)
		if !strings.Contains(out, want) {
			t.Fatalf("%v: %q", args, out)
		}
	}
	ok("versi terbaru", "migrate")
	ok("sudah berisi", "seed")
	_, err := db.Insert("login_locks", database.Row{"type": "ip", "subject": "203.0.113.5", "fails": 1, "strikes": 0, "created_at": "2000-01-01 00:00:00", "updated_at": "2000-01-01 00:00:00"})
	must(t, err)
	_, err = db.Insert("login_locks", database.Row{"type": "ip", "subject": "203.0.113.6", "fails": 1, "strikes": 0, "locked_until": "2999-01-01 00:00:00", "updated_at": "2000-01-01 00:00:00"})
	must(t, err)
	_, err = db.Insert("user_tokens", database.Row{"user_id": 1, "type": "reset", "token_hash": strings.Repeat("a", 64), "expires_at": "2000-01-01 00:00:00", "created_at": "2000-01-01 00:00:00"})
	must(t, err)
	_, err = db.Insert("settings", database.Row{"name": "audit_retention_days", "value": "30"})
	must(t, err)
	_, err = db.Insert("audit_logs", database.Row{"action": "lama", "entity": "x", "created_at": "2000-01-01 00:00:00"})
	must(t, err)
	out, err := run("prune")
	must(t, err)
	for _, want := range []string{"audit_logs   1", "login_locks  1", "user_tokens  1"} {
		if !strings.Contains(out, want) {
			t.Fatalf("prune: %q", out)
		}
	}
	ok("1 blokir", "unblock", "203.0.113.6")
	ok("0 blokir", "unblock", "all")
	if _, err := run("unblock", "bukan-apa-apa"); err == nil {
		t.Fatal("unblock sembarang harus ditolak")
	}
	sent := captureMail(t)
	ok("Terkirim", "mailtest", "tes@x.id")
	if len(*sent) != 1 {
		t.Fatalf("email: %v", *sent)
	}
	t.Setenv("ADMIN_PASSWORD", "rahasia123")
	ok("dibuat", "admin", "Dua", "dua@x.id")
	if _, err := run("tidakada"); err == nil {
		t.Fatal("perintah tak dikenal harus gagal")
	}
}
