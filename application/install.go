package application

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

// EnvFile = file tempat installer menyimpan sambungan database.
var EnvFile = ".env"

var installMutex sync.Mutex

// InstallerEnabled: aktif saat pengembangan, atau bila INSTALLER_ENABLED=true.
func InstallerEnabled(a *core.App) bool {
	if v, err := strconv.ParseBool(os.Getenv("INSTALLER_ENABLED")); err == nil {
		return v
	}
	return !a.Production
}

func installed(d *db.DB) bool {
	if d == nil {
		return false
	}
	n, err := d.New().CountAllResults("users")
	return err == nil && n > 0
}

// installGate mengarahkan aplikasi yang belum dipasang ke /install.
func installGate(a *core.App) func(c *core.Context) bool {
	var done atomic.Bool
	return func(c *core.Context) bool {
		if done.Load() {
			return true
		}
		if installed(c.DB) {
			done.Store(true)
			return true
		}
		if c.Path == "install" || c.Path == "health" || strings.HasPrefix(c.Path, "health/") {
			return true
		}
		if InstallerEnabled(a) {
			c.Redirect("install")
			return false
		}
		if c.DB == nil {
			c.Abort(503, "Database belum tersambung.")
			return false
		}
		return true
	}
}

type check struct {
	Label, Hint string
	OK, Fatal   bool
}

func writable(dir string) bool {
	if os.MkdirAll(dir, 0o755) != nil {
		return false
	}
	f, err := os.CreateTemp(dir, ".cek-*")
	if err != nil {
		return false
	}
	name := f.Name()
	return errors.Join(f.Close(), os.Remove(name)) == nil
}

func requirements(a *core.App, needsDB bool) []check {
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	out := []check{
		{"Folder view tersedia", "Jalankan server dari folder aplikasi (ada application/views).", exists(a.ViewPath), true},
		{"Folder assets tersedia", "Folder assets/ harus ikut disalin.", exists(filepath.Join(a.AssetPath, "css")), false},
		{"Folder storage bisa ditulis", "Dipakai untuk session dan log.", writable("storage"), false},
		{"Folder uploads bisa ditulis", "Dipakai untuk unggahan.", writable(a.UploadPath), false},
	}
	if needsDB {
		ok := writable(filepath.Dir(EnvFile))
		out = append(out, check{"File " + EnvFile + " bisa disimpan", "Tanpa ini sambungan harus disalin manual.", ok, false})
	}
	return out
}

var (
	hostRe   = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,255}$`)
	dbNameRe = regexp.MustCompile(`^[A-Za-z0-9_$\-]{1,64}$`)
	sqliteRe = regexp.MustCompile(`^[A-Za-z0-9_\-][A-Za-z0-9._\-]{0,63}$`)
)

func lineSafe(s string) bool { return !strings.ContainsAny(s, "\r\n\x00") }

// databaseInput memvalidasi isian database dan membuat DSN-nya.
func databaseInput(v map[string]string, errs map[string]string) (driver, dsn string) {
	driver = v["db_driver"]
	name := v["db_name"]
	if driver == "sqlite3" {
		if !sqliteRe.MatchString(name) {
			errs["db_name"] = "Isi nama file, mis. aplikasi.db."
		}
		return driver, name
	}
	if driver != "mysqli" && driver != "postgre" {
		errs["db_driver"] = "Pilih jenis database."
		return
	}
	if !hostRe.MatchString(v["db_host"]) {
		errs["db_host"] = "Isi nama server, mis. 127.0.0.1."
	}
	port := v["db_port"]
	if port == "" {
		port = map[string]string{"mysqli": "3306", "postgre": "5432"}[driver]
	}
	if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
		errs["db_port"] = "Port tidak valid."
	}
	user, pass := v["db_user"], v["db_pass"]
	if user == "" || len(user) > 80 || !lineSafe(user) || strings.ContainsAny(user, `:@/"'`) {
		errs["db_user"] = "Isi user database."
	}
	if len(pass) > 255 || !lineSafe(pass) {
		errs["db_pass"] = "Password tersebut tidak bisa dipakai."
	}
	if !dbNameRe.MatchString(name) {
		errs["db_name"] = "Hanya huruf, angka, _ dan - (maks. 64)."
	}
	address := net.JoinHostPort(v["db_host"], port)
	if driver == "mysqli" {
		cfg := mysql.NewConfig()
		cfg.User, cfg.Passwd, cfg.Net, cfg.Addr, cfg.DBName = user, pass, "tcp", address, name
		cfg.ParseTime, cfg.Loc = true, time.Local
		return driver, cfg.FormatDSN()
	}
	u := url.URL{Scheme: "postgres", User: url.UserPassword(user, pass), Host: address, Path: "/" + name, RawQuery: "sslmode=prefer"}
	return driver, u.String()
}

// openOrCreate membuka database; bila databasenya belum ada, dibuatkan.
func openOrCreate(driver, dsn, name string) (*db.DB, bool, error) {
	d, err := db.Open(driver, dsn)
	if err == nil {
		return d, false, nil
	}
	var server, statement string
	switch {
	case driver == "mysqli" && strings.Contains(err.Error(), "1049"):
		cfg, e := mysql.ParseDSN(dsn)
		if e != nil {
			return nil, false, e
		}
		cfg.DBName = ""
		server, statement = cfg.FormatDSN(), "CREATE DATABASE `"+name+"` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci"
	case driver == "postgre" && strings.Contains(err.Error(), "3D000"):
		u, e := url.Parse(dsn)
		if e != nil {
			return nil, false, e
		}
		u.Path = "/postgres"
		server, statement = u.String(), `CREATE DATABASE "`+name+`"`
	default:
		return nil, false, err
	}
	admin, e := db.Open(driver, server)
	if e != nil {
		return nil, false, e
	}
	_, e = admin.Exec(statement) // nama sudah divalidasi dbNameRe
	if e = errors.Join(e, admin.Close()); e != nil {
		return nil, false, e
	}
	d, err = db.Open(driver, dsn)
	return d, true, err
}

// writeEnv mengganti/menambah baris KEY=value tanpa mengubah baris lain.
func writeEnv(path string, values map[string]string, order []string) error {
	var lines []string
	seen := map[string]bool{}
	old, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s := bufio.NewScanner(strings.NewReader(string(old)))
	for s.Scan() {
		line := s.Text()
		k, _, ok := strings.Cut(strings.TrimSpace(line), "=")
		if v, replace := values[k]; ok && replace {
			if seen[k] {
				continue
			}
			line, seen[k] = k+"="+v, true
		}
		lines = append(lines, line)
	}
	if err := s.Err(); err != nil {
		return err
	}
	for _, k := range order {
		if !seen[k] {
			lines = append(lines, k+"="+values[k])
		}
	}
	if len(old) > 0 {
		if err := os.WriteFile(path+".bak", old, 0o600); err != nil {
			return err
		}
	}
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600)
}

type installResult struct {
	Error, Manual string
	Steps         []string
}

func runInstall(c *core.Context, v map[string]string, driver, dsn string) (db.Row, *installResult) {
	res := &installResult{}
	fail := func(format string, args ...any) (db.Row, *installResult) {
		res.Error = fmt.Sprintf(format, args...)
		return nil, res
	}
	d := c.DB
	if d == nil {
		opened, created, err := openOrCreate(driver, dsn, v["db_name"])
		if err != nil {
			return fail("Tidak bisa tersambung ke database: %v", err)
		}
		if created {
			res.Steps = append(res.Steps, "Database "+v["db_name"]+" dibuat")
		}
		keep := false
		defer func() {
			if !keep {
				if err := opened.Close(); err != nil {
					res.Error += " " + err.Error()
				}
			}
		}()
		if err := writeEnv(EnvFile, map[string]string{"DB_DRIVER": driver, "DB_DSN": dsn}, []string{"DB_DRIVER", "DB_DSN"}); err != nil {
			res.Manual = "DB_DRIVER=" + driver + "\nDB_DSN=" + dsn
			return fail("Sambungan berhasil, tetapi %s tidak bisa ditulis. Simpan teks di bawah ke file itu lalu jalankan ulang server.", EnvFile)
		}
		res.Steps = append(res.Steps, "Sambungan disimpan di "+EnvFile)
		d = opened.WithContext(c.R.Context())
		defer func() {
			if res.Error == "" {
				keep = true
				c.App.SetDatabase(opened)
			}
		}()
	}
	if err := MigrateLocked(d); err != nil {
		return fail("Migrasi gagal: %v", err)
	}
	res.Steps = append(res.Steps, "Semua tabel dibuat")
	if installed(d) {
		return fail("Database ini sudah berisi pengguna. Muat ulang halaman lalu masuk.")
	}
	err := d.Transaction(func(tx *db.DB) error {
		if _, err := tx.Where("name", "app_name").Delete("settings"); err != nil {
			return err
		}
		if _, err := tx.Insert("settings", db.Row{"name": "app_name", "value": v["app_name"], "updated_at": helpers.Now()}); err != nil {
			return err
		}
		return CreateUser(tx, v["admin_name"], v["admin_email"], v["admin_password"], "super_admin")
	})
	if err != nil {
		return fail("Pemasangan berhenti: %v", err)
	}
	res.Steps = append(res.Steps, "Nama aplikasi disimpan", "Akun administrator dibuat")
	c.DB = d
	delete(c.Cache, "settings")
	user, err := d.Where("email", v["admin_email"]).Row("users")
	if err != nil || user == nil {
		return fail("Akun administrator tidak ditemukan: %v", err)
	}
	return user, res
}

func install(c *core.Context) {
	if !InstallerEnabled(c.App) {
		c.Abort(404, "Halaman tidak ditemukan.")
		return
	}
	installMutex.Lock()
	defer installMutex.Unlock()
	if c.DB == nil { // permintaan yang menunggu giliran memakai database hasil pemasangan
		if d := c.App.Database(); d != nil {
			c.DB = d.WithContext(c.R.Context())
		}
	}
	if installed(c.DB) {
		c.Redirect("login")
		return
	}
	needsDB := c.DB == nil
	c.Layout = "auth"
	values := map[string]string{"app_name": "", "admin_name": "", "admin_email": "",
		"db_driver": "mysqli", "db_host": "127.0.0.1", "db_port": "", "db_user": "root", "db_name": "app"}
	errs := map[string]string{}
	show := func(res *installResult) {
		checks := requirements(c.App, needsDB)
		problems := 0
		for _, k := range checks {
			if !k.OK {
				problems++
			}
		}
		c.View("install/index", map[string]any{"Title": "Pemasangan", "NeedsDB": needsDB, "Checks": checks, "Problems": problems,
			"V": values, "E": errs, "Result": res})
	}
	if !c.IsPost() {
		show(nil)
		return
	}
	for _, k := range []string{"app_name", "admin_name", "admin_email", "db_driver", "db_host", "db_port", "db_user", "db_name"} {
		values[k] = strings.TrimSpace(c.Post(k))
	}
	password := c.Post("admin_password")
	if n := utf8.RuneCountInString(values["app_name"]); n == 0 || n > 60 {
		errs["app_name"] = "Isi nama aplikasi (maks. 60 karakter)."
	}
	if n := utf8.RuneCountInString(values["admin_name"]); n == 0 || n > 100 {
		errs["admin_name"] = "Isi nama Anda (maks. 100 karakter)."
	}
	if !helpers.ValidEmail(values["admin_email"]) || len(values["admin_email"]) > 190 {
		errs["admin_email"] = "Isi email yang valid."
	}
	switch {
	case utf8.RuneCountInString(password) < 8:
		errs["admin_password"] = "Minimal 8 karakter."
	case len(password) > 72:
		errs["admin_password"] = "Maksimal 72 byte."
	case password != c.Post("admin_password_confirm"):
		errs["admin_password_confirm"] = "Kedua password tidak sama."
	}
	var driver, dsn string
	if needsDB {
		input := map[string]string{"db_pass": c.Post("db_pass")}
		for k, v := range values {
			input[k] = v
		}
		driver, dsn = databaseInput(input, errs)
	}
	for _, k := range requirements(c.App, needsDB) {
		if k.Fatal && !k.OK {
			errs["server"] = "Server belum memenuhi syarat di atas."
		}
	}
	if len(errs) > 0 {
		c.Status(422)
		show(nil)
		return
	}
	input := map[string]string{"admin_password": password}
	for k, v := range values {
		input[k] = v
	}
	user, res := runInstall(c, input, driver, dsn)
	if res.Error != "" {
		c.Status(422)
		needsDB = c.App.Database() == nil
		if needsDB {
			c.DB = nil
		}
		show(res)
		return
	}
	c.Layout = ""
	logInAs(c, user)
	logCreate(c, "users", user.String("id"), who(user), map[string]any{"name": user.String("name"), "email": user.String("email"), "role": "super_admin"})
	logEvent(c, "install", "installer", "", values["app_name"], map[string]any{"steps": strings.Join(res.Steps, "; ")})
	c.Session.SetFlashdata("success", "Selesai! "+strings.Join(res.Steps, ". ")+".")
	c.Redirect("dashboard")
}
