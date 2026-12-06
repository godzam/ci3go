package health

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	"github.com/godzam/ci3go/system/session"
	"time"
)

// healthReply memakai bentuk JSON yang sama dengan aplikasi PHP.
func healthReply(c *core.Context, checks map[string]bool, started time.Time) {
	status, code := "ok", 200
	for _, ok := range checks {
		if !ok {
			status, code = "error", 503
		}
	}
	out := map[string]any{"status": status, "checks": checks, "time": time.Now().Format(time.RFC3339)}
	if !started.IsZero() {
		out["ms"] = time.Since(started).Milliseconds()
		c.Header("Cache-Control", "no-store")
	}
	c.JSON(code, out)
}

// health = liveness. Selama menunggu pemasangan lewat /install, aplikasi tetap
// dianggap hidup agar container tidak dimatikan sebelum sempat dipasang.
func health(c *core.Context) {
	checks := map[string]bool{"app": true, "database": c.DB != nil}
	if c.DB == nil && application.InstallerEnabled(c.App) {
		c.JSON(200, map[string]any{"status": "ok", "checks": checks, "time": time.Now().Format(time.RFC3339)})
		return
	}
	healthReply(c, checks, time.Time{})
}

// ready = /health/ready: query, migrasi lengkap, cache, dan folder unggahan.
func ready(c *core.Context) {
	started := time.Now()
	checks := map[string]bool{"database": false, "migrations": false, "cache": false, "storage": false}
	if c.DB != nil {
		_, err := c.DB.Query("SELECT 1")
		checks["database"] = err == nil
		r, err := c.DB.New().Row("migrations")
		checks["migrations"] = err == nil && r != nil && r.Int("version") >= application.Migrations[len(application.Migrations)-1].Version
	}
	key := "health:" + session.Token()
	if c.App.Cache.Save(key, []byte("ok"), 10*time.Second) == nil {
		v, ok := c.App.Cache.Get(key)
		checks["cache"] = ok && string(v) == "ok" && c.App.Cache.Delete(key) == nil
	}
	checks["storage"] = application.Writable(c.App.UploadPath)
	healthReply(c, checks, started)
}
