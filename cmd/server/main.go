// Command server = index.php + console CI3.
//
//	go run ./cmd/server                 jalankan server (belum terpasang? buka /install)
//	go run ./cmd/server migrate         lihat "go run ./cmd/server help" untuk perintah lain
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/application/modules"
	"github.com/godzam/ci3go/system/cache"
	"github.com/godzam/ci3go/system/core"
	"github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/session"
)

func loadEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(s.Text()), "=")
		if !ok || strings.HasPrefix(k, "#") {
			continue
		}
		if _, set := os.LookupEnv(k); !set {
			os.Setenv(k, strings.Trim(strings.TrimSpace(v), `"'`))
		}
	}
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// logTo menyalin log ke file (LOG_PATH=storage/logs) selain ke layar.
func logTo(dir string) {
	if dir == "" {
		return
	}
	must(os.MkdirAll(dir, 0o700))
	f, err := os.OpenFile(filepath.Join(dir, "app.log"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	must(err)
	log.SetOutput(io.MultiWriter(os.Stderr, f))
}

func healthCheck(addr string) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := &http.Client{Timeout: 3 * time.Second}
	res, err := client.Get("http://" + net.JoinHostPort(host, port) + "/health")
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	return nil
}

func main() {
	modules.Register()
	loadEnv(".env")
	logTo(os.Getenv("LOG_PATH"))
	if tz := os.Getenv("TIMEZONE"); tz != "" {
		loc, err := time.LoadLocation(tz)
		must(err)
		time.Local = loc
	}
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "serve" {
		args = nil
	}
	addr := env("ADDR", "127.0.0.1:8080")
	baseURL := env("BASE_URL", "http://localhost:8080/")
	if len(args) == 1 {
		switch args[0] {
		case "help", "-h", "--help":
			fmt.Println(application.ConsoleHelp + "\n  make:crud <key> ...          tulis modul CRUD sebagai kode Go (lihat: server make:crud --help)")
			return
		case "health":
			must(healthCheck(addr))
			return
		}
	}
	app := core.New()
	app.BaseURL = baseURL
	app.Production = env("CI_ENV", "development") == "production"
	app.TrustProxy = env("TRUST_PROXY", "") == "true"

	// Tanpa DB_DSN dan belum ada file SQLite = belum dikonfigurasi (installer menanyakan database).
	_, statErr := os.Stat("ci3go.db")
	configured := os.Getenv("DB_DSN") != "" || statErr == nil
	var db *database.DB
	var err error
	if len(args) > 0 || configured || !application.InstallerEnabled(app) {
		db, err = database.Open(env("DB_DRIVER", "sqlite3"), env("DB_DSN", "ci3go.db"))
		if err != nil {
			if len(args) > 0 || !application.InstallerEnabled(app) {
				log.Fatal(err)
			}
			log.Printf("database belum bisa dipakai: %v (buka /install)", err)
			db = nil
		}
	}
	if len(args) > 0 && args[0] == "make:crud" {
		var closeErr error
		if db != nil {
			defer func() { closeErr = db.Close() }()
		}
		must(errors.Join(makeCRUD(args[1:], db, os.Stdout), closeErr))
		return
	}
	if len(args) > 0 {
		err := application.Console(db, baseURL, args, os.Stdout)
		must(errors.Join(err, db.Close()))
		return
	}
	if db != nil && os.Getenv("AUTO_MIGRATE") == "true" {
		must(application.MigrateLocked(db))
	}
	app.DB = db

	var store cache.Store
	driver := env("SESSION_DRIVER", "files")
	if driver == "database" && db == nil {
		log.Print("SESSION_DRIVER=database butuh database; sementara memakai file")
		driver = "files"
	}
	switch driver {
	case "files":
		store, err = cache.NewFile(env("SESSION_PATH", "storage/sessions"))
	case "database":
		store, err = session.NewDBStore(db)
	case "redis":
		store, err = cache.NewRedis(env("REDIS_URL", "redis://127.0.0.1:6379/0"), "ci3go:")
	case "memcached":
		store, err = cache.NewMemcached(env("MEMCACHED_SERVERS", "127.0.0.1:11211"), "ci3go:")
	case "memory":
		store = cache.NewMemory()
	default:
		log.Fatalf("SESSION_DRIVER %q tidak dikenal", driver)
	}
	must(err)
	app.Sessions = &session.Manager{Store: store, Cookie: "ci3go_session", TTL: 2 * time.Hour,
		Secure: strings.HasPrefix(app.BaseURL, "https://")}
	application.Register(app)
	if u := os.Getenv("LEGACY_PHP_URL"); u != "" {
		must(app.LegacyPHP(u))
		app.GoPaths = strings.Split(env("GO_PATHS", "health"), ",")
	}
	srv := &http.Server{Addr: addr, Handler: app, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	stop, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-stop.Done()
		ctx, c := context.WithTimeout(context.Background(), 20*time.Second)
		defer c()
		if err := srv.Shutdown(ctx); err != nil {
			log.Printf("berhenti: %v", err)
		}
	}()
	log.Println("listen", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-done
	if d := app.Database(); d != nil {
		must(d.Close())
	}
}
