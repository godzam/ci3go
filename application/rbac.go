package application

import (
	"slices"
	"strings"
	"time"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

type Perm struct{ Key, Label string }

type PermGroup struct {
	Key, Label string
	Perms      []Perm
}

func group(key, label string, pairs ...string) PermGroup {
	g := PermGroup{Key: key, Label: label}
	for i := 0; i+1 < len(pairs); i += 2 {
		g.Perms = append(g.Perms, Perm{key + "." + pairs[i], pairs[i+1]})
	}
	return g
}

// permissionGroups = config/permissions.php. Aplikasi boleh menambah grup sendiri.
var permissionGroups = []PermGroup{
	group("users", "Pengguna", "view", "Melihat daftar pengguna", "assign_role", "Mengubah role pengguna"),
	group("roles", "Role", "view", "Melihat role", "create", "Membuat role", "edit", "Mengubah role", "delete", "Menghapus role"),
	group("menus", "Menu", "view", "Melihat menu builder", "create", "Menambah menu", "edit", "Mengubah menu", "delete", "Menghapus menu"),
	group("pages", "Halaman", "view", "Melihat page builder", "create", "Membuat halaman", "edit", "Mengubah halaman", "delete", "Menghapus halaman", "html", "Menulis HTML mentah"),
	group("settings", "Pengaturan", "manage", "Mengubah pengaturan"),
	group("security", "Keamanan login", "view", "Melihat blokir", "unblock", "Membuka blokir"),
	group("audit", "Audit log", "view", "Melihat audit log"),
}

// AddPermissionGroup mendaftarkan izin milik modul aplikasi Anda.
func AddPermissionGroup(key, label string, pairs ...string) {
	permissionGroups = append(permissionGroups, group(key, label, pairs...))
}

func builtinPermissions() []string {
	var out []string
	for _, g := range permissionGroups {
		for _, p := range g.Perms {
			out = append(out, p.Key)
		}
	}
	return out
}

// allGroups = izin bawaan ditambah izin modul hasil CRUD generator.
func allGroups(c *core.Context) []PermGroup {
	out := slices.Clone(permissionGroups)
	for _, m := range modules(c) {
		g := PermGroup{Key: m.Slug, Label: m.Title}
		for _, p := range m.permissions() {
			g.Perms = append(g.Perms, Perm{p, strings.TrimPrefix(p, m.Slug+".")})
		}
		out = append(out, g)
	}
	return out
}

func allPermissions(c *core.Context) []string {
	var out []string
	for _, g := range allGroups(c) {
		for _, p := range g.Perms {
			out = append(out, p.Key)
		}
	}
	return out
}

// currentUser membaca ulang user dari database sekali per request.
func currentUser(c *core.Context) db.Row {
	id := c.Session.Userdata("user_id")
	if id == "" || c.DB == nil {
		return nil
	}
	if u, ok := c.Cache["user:"+id].(db.Row); ok {
		return u
	}
	u, err := c.DB.Where("id", id).Row("users")
	c.Check(err)
	if u != nil && c.Session.Userdata("pw") != passwordMark(u) {
		u = nil // password diganti: session lama tidak berlaku
	}
	cacheSet(c, "user:"+id, u)
	return u
}

func isSuper(c *core.Context) bool {
	u := currentUser(c)
	return u != nil && u.String("role") == "super_admin"
}

func userPermissions(c *core.Context) map[string]bool {
	if p, ok := c.Cache["perms"].(map[string]bool); ok {
		return p
	}
	out := map[string]bool{}
	if u := currentUser(c); u != nil {
		rows, err := c.DB.From("roles r").Select("p.permission").Join("role_permissions p", "p.role_id = r.id").Where("r.slug", u.String("role")).Get()
		c.Check(err)
		for _, r := range rows {
			out[r.String("permission")] = true
		}
		cacheSet(c, "perms", out)
	}
	return out
}

// Can = can('modul.aksi').
func Can(c *core.Context, permission string) bool {
	return currentUser(c) != nil && (isSuper(c) || userPermissions(c)[permission])
}

// RequireLogin dan Require dipakai oleh controller aplikasi Anda.
func RequireLogin(next core.Handler) core.Handler {
	return func(c *core.Context) {
		if currentUser(c) == nil {
			if c.R.Method == "GET" {
				c.Session.SetUserdata("redirect_after_login", c.Path)
			}
			c.Redirect("login")
			return
		}
		next(c)
	}
}

func Require(permission string, next core.Handler) core.Handler {
	return RequireLogin(func(c *core.Context) {
		if !Can(c, permission) {
			c.Abort(403, "Anda tidak punya izin untuk halaman ini.")
			return
		}
		next(c)
	})
}

func superOnly(next core.Handler) core.Handler {
	return RequireLogin(func(c *core.Context) {
		if !isSuper(c) {
			c.Abort(403, "Khusus super admin.")
			return
		}
		next(c)
	})
}

// Aturan blokir sama dengan App\Security\LoginLockPolicy.
type LockPolicy struct {
	Max, Strikes     int
	Block, LongBlock time.Duration
}

var DefaultPolicy = LockPolicy{5, 3, time.Hour, 24 * time.Hour}

const strikeDecay = 7 * 24 * time.Hour

type LockState struct {
	Fails, Strikes      int
	LockedUntil, LastAt time.Time
}

func (s LockState) AfterFailure(now time.Time) LockState { return s.After(now, DefaultPolicy) }

func (s LockState) After(now time.Time, p LockPolicy) LockState {
	if s.LockedUntil.After(now) {
		return s
	}
	if !s.LastAt.IsZero() {
		if q := now.Sub(s.LastAt); q > strikeDecay {
			s.Fails, s.Strikes = 0, 0
		} else if q > p.Block {
			s.Fails = 0
		}
	}
	s.Fails++
	s.LastAt = now
	if s.Fails >= p.Max {
		s.Strikes, s.Fails = s.Strikes+1, 0
		d := p.Block
		if s.Strikes >= p.Strikes {
			d = p.LongBlock
		}
		s.LockedUntil = now.Add(d)
	}
	return s
}

func parseTime(v any) time.Time {
	if t, ok := v.(time.Time); ok {
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
	}
	s, _ := v.(string)
	for _, f := range []string{helpers.MySQL, time.RFC3339} {
		if t, err := time.ParseInLocation(f, s, time.Local); err == nil {
			if f == time.RFC3339 { // driver mengembalikan DATETIME tanpa zona sebagai UTC
				return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, time.Local)
			}
			return t
		}
	}
	return time.Time{}
}

func stamp(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Format(helpers.MySQL)
}

type subject struct{ kind, id string }

func lockRow(c *core.Context, tx *db.DB, s subject) (db.Row, LockState) {
	r, err := tx.Where("type", s.kind).Where("subject", s.id).Row("login_locks")
	c.Check(err)
	if r == nil {
		return nil, LockState{}
	}
	return r, LockState{int(r.Int("fails")), int(r.Int("strikes")), parseTime(r["locked_until"]), parseTime(r["last_fail_at"])}
}

// blockedFor = sisa waktu blokir terlama dari semua subjek.
func blockedFor(c *core.Context, subjects []subject) time.Duration {
	var left time.Duration
	for _, s := range subjects {
		if _, st := lockRow(c, c.DB, s); !st.LockedUntil.IsZero() {
			left = max(left, time.Until(st.LockedUntil))
		}
	}
	return left
}

func recordFailure(c *core.Context, subjects []subject, label string) {
	policy := lockPolicy(c)
	var locked []subject
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		for _, s := range subjects {
			r, before := lockRow(c, tx, s)
			st := before.After(time.Now(), policy)
			if st.Strikes > before.Strikes {
				locked = append(locked, s)
			}
			row := db.Row{"fails": st.Fails, "strikes": st.Strikes, "locked_until": stamp(st.LockedUntil),
				"last_fail_at": stamp(st.LastAt), "updated_at": helpers.Now()}
			var err error
			if r == nil {
				row["type"], row["subject"], row["created_at"] = s.kind, s.id, helpers.Now()
				_, err = tx.Insert("login_locks", row)
			} else {
				_, err = tx.Where("id", r["id"]).Update("login_locks", row)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}))
	for _, s := range locked {
		logEvent(c, "block", "security", s.id, s.kind+" "+label, nil)
	}
}

func clearLocks(c *core.Context, subjects []subject) {
	for _, s := range subjects {
		_, err := c.DB.Where("type", s.kind).Where("subject", s.id).Delete("login_locks")
		c.Check(err)
	}
}
