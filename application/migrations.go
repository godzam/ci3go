// Package application = folder application/ CI3.
package application

import (
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

func ID() db.Field {
	return db.Field{Name: "id", Type: "INT", Constraint: "11", Unsigned: true, AutoInc: true}
}

func Str(n, size string, null bool) db.Field {
	return db.Field{Name: n, Type: "VARCHAR", Constraint: size, Null: null}
}

func num(n string, null bool) db.Field {
	f := db.Field{Name: n, Type: "INT", Constraint: "11", Null: null}
	if !null {
		f.Default = 0
	}
	return f
}

func Ref(n string, null bool) db.Field {
	f := num(n, null)
	f.Unsigned = true
	return f
}

func Flag(n string, def int) db.Field {
	return db.Field{Name: n, Type: "TINYINT", Constraint: "1", Default: def}
}

func Long(n string) db.Field { return db.Field{Name: n, Type: "TEXT", Null: true} }

func Date(n string) db.Field { return db.Field{Name: n, Type: "DATETIME", Null: true} }

type index struct {
	name    string
	unique  bool
	columns []string
}

// table membuat tabel beserta indeksnya bila belum ada.
func Table(d *db.DB, name string, fields []db.Field, primary []string, indexes ...index) error {
	if d.TableExists(name) {
		return nil
	}
	if err := d.CreateTable(name, fields, primary...); err != nil {
		return err
	}
	for _, i := range indexes {
		if err := d.CreateIndex(i.name, name, i.unique, i.columns...); err != nil {
			return err
		}
	}
	return nil
}

func Unique(name string, cols ...string) index { return index{name, true, cols} }

func Key(name string, cols ...string) index { return index{name, false, cols} }

func Grant(d *db.DB, slug string, permissions ...string) error {
	r, err := d.Where("slug", slug).Row("roles")
	if err != nil || r == nil {
		return err
	}
	for _, p := range permissions {
		n, err := d.Where("role_id", r["id"]).Where("permission", p).CountAllResults("role_permissions")
		if err != nil {
			return err
		}
		if n == 0 {
			if _, err := d.Insert("role_permissions", db.Row{"role_id": r["id"], "permission": p}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Migrations memakai nomor versi yang sama dengan application/migrations di
// codeigniter3-new, sehingga PHP dan Go bisa berbagi satu database. Setiap
// langkah aman diulang.
var Migrations = []db.Migration{
	{Version: 20260813120000, Up: func(d *db.DB) error {
		return Table(d, "users", []db.Field{ID(), Str("name", "255", false), Str("email", "255", false), Str("password", "255", false),
			{Name: "role", Type: "VARCHAR", Constraint: "50", Default: "user"}, Date("created_at"), Date("updated_at")},
			[]string{"id"}, Unique("users_unique", "email"))
	}},
	{Version: 20261001000000, Up: func(d *db.DB) error {
		return Table(d, "settings", []db.Field{Str("name", "100", false), Long("value"), Date("updated_at")}, []string{"name"})
	}},
	{Version: 20261002000000, Up: func(d *db.DB) error {
		if err := Table(d, "roles", []db.Field{ID(), Str("slug", "50", false), Str("name", "100", false), Str("description", "255", true),
			Flag("is_system", 0), Flag("is_default", 0), Date("created_at"), Date("updated_at")},
			[]string{"id"}, Unique("roles_unique", "slug")); err != nil {
			return err
		}
		if err := Table(d, "role_permissions", []db.Field{Ref("role_id", false), Str("permission", "100", false)},
			[]string{"role_id", "permission"}); err != nil {
			return err
		}
		n, err := d.New().CountAllResults("roles")
		if err != nil || n > 0 {
			return err
		}
		for _, r := range [][]any{{"super_admin", "Super admin", 1, 0}, {"admin", "Admin", 1, 0}, {"user", "User", 1, 1}} {
			if _, err := d.Insert("roles", db.Row{"slug": r[0], "name": r[1], "is_system": r[2], "is_default": r[3],
				"created_at": helpers.Now(), "updated_at": helpers.Now()}); err != nil {
				return err
			}
		}
		return Grant(d, "admin", "users.view", "users.assign_role", "roles.view", "roles.create", "roles.edit", "roles.delete", "settings.manage")
	}},
	{Version: 20261004000000, Up: func(d *db.DB) error {
		if err := Table(d, "login_locks", []db.Field{ID(), Str("type", "10", false), Str("subject", "64", false), num("fails", false), num("strikes", false),
			Date("locked_until"), Date("last_fail_at"), Date("created_at"), Date("updated_at")},
			[]string{"id"}, Unique("login_locks_unique", "type", "subject")); err != nil {
			return err
		}
		if err := Table(d, "audit_logs", []db.Field{ID(), Date("created_at"), Ref("actor_id", true), Str("actor_name", "100", true), Str("actor_email", "190", true),
			Str("ip", "45", true), Str("action", "40", false), Str("entity", "60", false), Str("entity_id", "64", true),
			Str("label", "190", true), Long("changes")}, []string{"id"},
			Key("audit_logs_created", "created_at"), Key("audit_logs_entity", "entity", "action")); err != nil {
			return err
		}
		return Grant(d, "admin", "security.view", "security.unblock", "audit.view")
	}},
	{Version: 20261005000000, Up: func(d *db.DB) error { // dipakai PHP bila SESSION_DRIVER=database
		return Table(d, "ci_sessions", []db.Field{Str("id", "128", false), Str("ip_address", "45", false),
			{Name: "timestamp", Type: "INT", Constraint: "10", Unsigned: true, Default: 0}, {Name: "data", Type: "BLOB"}},
			[]string{"id"}, Key("ci_sessions_timestamp", "timestamp"))
	}},
	{Version: 20261008000000, Up: func(d *db.DB) error {
		if !d.FieldExists("email_verified_at", "users") {
			if err := d.AddColumn("users", Date("email_verified_at")); err != nil {
				return err
			}
			if _, err := d.Exec("UPDATE users SET email_verified_at = COALESCE(created_at, ?) WHERE email_verified_at IS NULL", helpers.Now()); err != nil {
				return err
			}
		}
		if !d.FieldExists("google_sub", "users") {
			if err := d.AddColumn("users", Str("google_sub", "64", true)); err != nil {
				return err
			}
			if err := d.CreateIndex("users_google_sub_unique", "users", true, "google_sub"); err != nil {
				return err
			}
		}
		return Table(d, "user_tokens", []db.Field{ID(), Ref("user_id", false), Str("type", "20", false),
			{Name: "token_hash", Type: "CHAR", Constraint: "64"}, {Name: "expires_at", Type: "DATETIME"}, Date("used_at"), {Name: "created_at", Type: "DATETIME"}},
			[]string{"id"}, Unique("user_tokens_hash_unique", "token_hash"), Key("user_tokens_user_type", "user_id", "type"), Key("user_tokens_expires", "expires_at"))
	}},
	{Version: 20261011000000, Up: func(d *db.DB) error { // izin menus/pages kini diberikan migrasi modulnya masing-masing
		return nil
	}},
}

// CreateUser dipakai oleh console untuk membuat pengguna pertama.
func CreateUser(d *db.DB, name, email, password, role string) error {
	h, err := helpers.PasswordHash(password)
	if err != nil {
		return err
	}
	_, err = d.Insert("users", db.Row{"name": name, "email": email, "password": h, "role": role,
		"email_verified_at": helpers.Now(), "created_at": helpers.Now(), "updated_at": helpers.Now()})
	return err
}
