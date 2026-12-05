package application

import (
	"slices"
	"time"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

var Permissions = []string{
	"users.view", "users.assign_role", "roles.view", "roles.edit",
	"security.view", "security.unblock", "audit.view", "settings.manage",
}

// currentUser membaca ulang user dari database di tiap request.
func currentUser(c *core.Context) db.Row {
	id := c.Session.Userdata("user_id")
	if id == "" {
		return nil
	}
	u, err := c.DB.Where("id", id).Row("users")
	c.Check(err)
	return u
}

func Can(c *core.Context, permission string) bool {
	u := currentUser(c)
	if u == nil {
		return false
	}
	if u.String("role") == "super_admin" {
		return true
	}
	n, err := c.DB.From("roles r").Join("role_permissions p", "p.role_id = r.id").
		Where("r.slug", u.String("role")).Where("p.permission", permission).CountAllResults()
	c.Check(err)
	return n > 0
}

func requireLogin(next core.Handler) core.Handler {
	return func(c *core.Context) {
		if currentUser(c) == nil {
			c.Redirect("login")
			return
		}
		next(c)
	}
}

func require(permission string, next core.Handler) core.Handler {
	return requireLogin(func(c *core.Context) {
		if !Can(c, permission) {
			c.Abort(403, "Anda tidak punya izin untuk halaman ini.")
			return
		}
		next(c)
	})
}

func audit(c *core.Context, action, entity, id, label string) {
	row := db.Row{"created_at": helpers.Now(), "ip": c.IPAddress(), "action": action, "entity": entity,
		"entity_id": id, "label": helpers.CharacterLimiter(label, 180)}
	if u := currentUser(c); u != nil {
		row["actor_id"], row["actor_name"], row["actor_email"] = u.Int("id"), u.String("name"), u.String("email")
	}
	_, err := c.DB.Insert("audit_logs", row)
	c.Check(err)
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

func blocked(c *core.Context, subjects []subject) bool {
	for _, s := range subjects {
		if _, st := lockRow(c, c.DB, s); st.LockedUntil.After(time.Now()) {
			return true
		}
	}
	return false
}

func recordFailure(c *core.Context, subjects []subject) {
	policy := lockPolicy(c)
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		for _, s := range subjects {
			r, st := lockRow(c, tx, s)
			st = st.After(time.Now(), policy)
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
}

func validRole(c *core.Context, slug string) bool {
	n, err := c.DB.Where("slug", slug).CountAllResults("roles")
	c.Check(err)
	return n > 0
}

// allPermissions = izin bawaan ditambah izin modul hasil CRUD generator.
func allPermissions(c *core.Context) []string {
	out := slices.Clone(Permissions)
	for _, m := range modules(c) {
		out = append(out, m.permissions()...)
	}
	return out
}
