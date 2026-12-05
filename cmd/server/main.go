// Command server = index.php + console CI3.
//
//	go run ./cmd/server migrate
//	go run ./cmd/server admin "Nama" email@contoh.id   (password dari env ADMIN_PASSWORD)
//	go run ./cmd/server
package main

import (
	"bufio"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
	_ "time/tzdata"

	"github.com/godzam/ci3go/application"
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

func main() {
	loadEnv(".env")
	if tz := os.Getenv("TIMEZONE"); tz != "" {
		loc, err := time.LoadLocation(tz)
		must(err)
		time.Local = loc
	}
	db, err := database.Open(env("DB_DRIVER", "sqlite3"), env("DB_DSN", "ci3go.db"))
	must(err)
	defer db.Close()
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "migrate":
			must(application.Migrate(db))
		case "admin":
			pw := os.Getenv("ADMIN_PASSWORD")
			if len(os.Args) != 4 || len(pw) < 8 {
				log.Fatal(`pakai: ADMIN_PASSWORD=... server admin "Nama" email (password min. 8)`)
			}
			must(application.CreateUser(db, os.Args[2], os.Args[3], pw, "super_admin"))
		default:
			log.Fatal("perintah: migrate | admin")
		}
		log.Println("selesai")
		return
	}
	var store cache.Store
	switch d := env("SESSION_DRIVER", "files"); d {
	case "files":
		store, err = cache.NewFile(env("SESSION_PATH", "storage/sessions"))
	case "database":
		store, err = session.NewDBStore(db)
	case "redis":
		store, err = cache.NewRedis(env("REDIS_URL", "redis://127.0.0.1:6379/0"), "ci3go:")
	case "memory":
		store = cache.NewMemory()
	default:
		log.Fatalf("SESSION_DRIVER %q tidak dikenal", d)
	}
	must(err)
	app := core.New()
	app.DB = db
	app.BaseURL = env("BASE_URL", "http://localhost:8080/")
	app.Production = env("CI_ENV", "development") == "production"
	app.TrustProxy = env("TRUST_PROXY", "") == "true"
	app.Sessions = &session.Manager{Store: store, Cookie: "ci3go_session", TTL: 2 * time.Hour,
		Secure: strings.HasPrefix(app.BaseURL, "https://")}
	application.Register(app)
	if u := os.Getenv("LEGACY_PHP_URL"); u != "" {
		must(app.LegacyPHP(u))
		app.GoPaths = strings.Split(env("GO_PATHS", "health"), ",")
	}
	addr := env("ADDR", "127.0.0.1:8080")
	log.Println("listen", addr)
	srv := &http.Server{Addr: addr, Handler: app, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	must(srv.ListenAndServe())
}
