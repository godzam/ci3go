// Package application = folder application/ CI3.
package application

import (
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

func id() db.Field {
	return db.Field{Name: "id", Type: "INT", Constraint: "11", Unsigned: true, AutoInc: true}
}
func str(n, size string, null bool) db.Field {
	return db.Field{Name: n, Type: "VARCHAR", Constraint: size, Null: null}
}
func num(n string, null bool) db.Field {
	f := db.Field{Name: n, Type: "INT", Constraint: "11", Null: null}
	if !null {
		f.Default = 0
	}
	return f
}
func ref(n string, null bool) db.Field {
	f := num(n, null)
	f.Unsigned = true
	return f
}
func flag(n string, def int) db.Field {
	return db.Field{Name: n, Type: "TINYINT", Constraint: "1", Default: def}
}
func long(n string) db.Field { return db.Field{Name: n, Type: "TEXT", Null: true} }
func date(n string) db.Field { return db.Field{Name: n, Type: "DATETIME", Null: true} }

type index struct {
	name    string
	unique  bool
	columns []string
}

// table membuat tabel beserta indeksnya bila belum ada.
func table(d *db.DB, name string, fields []db.Field, primary []string, indexes ...index) error {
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

func unique(name string, cols ...string) index { return index{name, true, cols} }
func key(name string, cols ...string) index    { return index{name, false, cols} }

func grant(d *db.DB, slug string, permissions ...string) error {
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
		return table(d, "users", []db.Field{id(), str("name", "255", false), str("email", "255", false), str("password", "255", false),
			{Name: "role", Type: "VARCHAR", Constraint: "50", Default: "user"}, date("created_at"), date("updated_at")},
			[]string{"id"}, unique("users_unique", "email"))
	}},
	{Version: 20261001000000, Up: func(d *db.DB) error {
		return table(d, "settings", []db.Field{str("name", "100", false), long("value"), date("updated_at")}, []string{"name"})
	}},
	{Version: 20261002000000, Up: func(d *db.DB) error {
		if err := table(d, "roles", []db.Field{id(), str("slug", "50", false), str("name", "100", false), str("description", "255", true),
			flag("is_system", 0), flag("is_default", 0), date("created_at"), date("updated_at")},
			[]string{"id"}, unique("roles_unique", "slug")); err != nil {
			return err
		}
		if err := table(d, "role_permissions", []db.Field{ref("role_id", false), str("permission", "100", false)},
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
		return grant(d, "admin", "users.view", "users.assign_role", "roles.view", "roles.create", "roles.edit", "roles.delete", "settings.manage")
	}},
	{Version: 20261003000000, Up: func(d *db.DB) error {
		return table(d, "crud_modules", []db.Field{id(), str("slug", "30", false), str("table_name", "60", false), str("title", "60", false),
			{Name: "icon", Type: "VARCHAR", Constraint: "64", Default: "bi-table"}, {Name: "definition", Type: "TEXT"},
			date("created_at"), date("updated_at")}, []string{"id"}, unique("crud_modules_unique", "slug"))
	}},
	{Version: 20261004000000, Up: func(d *db.DB) error {
		if err := table(d, "login_locks", []db.Field{id(), str("type", "10", false), str("subject", "64", false), num("fails", false), num("strikes", false),
			date("locked_until"), date("last_fail_at"), date("created_at"), date("updated_at")},
			[]string{"id"}, unique("login_locks_unique", "type", "subject")); err != nil {
			return err
		}
		if err := table(d, "audit_logs", []db.Field{id(), date("created_at"), ref("actor_id", true), str("actor_name", "100", true), str("actor_email", "190", true),
			str("ip", "45", true), str("action", "40", false), str("entity", "60", false), str("entity_id", "64", true),
			str("label", "190", true), long("changes")}, []string{"id"},
			key("audit_logs_created", "created_at"), key("audit_logs_entity", "entity", "action")); err != nil {
			return err
		}
		return grant(d, "admin", "security.view", "security.unblock", "audit.view")
	}},
	{Version: 20261005000000, Up: func(d *db.DB) error { // dipakai PHP bila SESSION_DRIVER=database
		return table(d, "ci_sessions", []db.Field{str("id", "128", false), str("ip_address", "45", false),
			{Name: "timestamp", Type: "INT", Constraint: "10", Unsigned: true, Default: 0}, {Name: "data", Type: "BLOB"}},
			[]string{"id"}, key("ci_sessions_timestamp", "timestamp"))
	}},
	{Version: 20261008000000, Up: func(d *db.DB) error {
		if !d.FieldExists("email_verified_at", "users") {
			if err := d.AddColumn("users", date("email_verified_at")); err != nil {
				return err
			}
			if _, err := d.Exec("UPDATE users SET email_verified_at = COALESCE(created_at, ?) WHERE email_verified_at IS NULL", helpers.Now()); err != nil {
				return err
			}
		}
		if !d.FieldExists("google_sub", "users") {
			if err := d.AddColumn("users", str("google_sub", "64", true)); err != nil {
				return err
			}
			if err := d.CreateIndex("users_google_sub_unique", "users", true, "google_sub"); err != nil {
				return err
			}
		}
		return table(d, "user_tokens", []db.Field{id(), ref("user_id", false), str("type", "20", false),
			{Name: "token_hash", Type: "CHAR", Constraint: "64"}, {Name: "expires_at", Type: "DATETIME"}, date("used_at"), {Name: "created_at", Type: "DATETIME"}},
			[]string{"id"}, unique("user_tokens_hash_unique", "token_hash"), key("user_tokens_user_type", "user_id", "type"), key("user_tokens_expires", "expires_at"))
	}},
	{Version: 20261009000000, Up: func(d *db.DB) error {
		return table(d, "menus", []db.Field{id(), ref("parent_id", true), {Name: "type", Type: "VARCHAR", Constraint: "20", Default: "link"},
			str("label", "120", false), str("icon", "60", true), str("url", "255", true), str("permission", "100", true),
			flag("super_admin", 0), {Name: "position", Type: "INT", Unsigned: true, Default: 0}, flag("is_active", 1), date("created_at"), date("updated_at")},
			[]string{"id"}, key("menus_parent_id", "parent_id"), key("menus_position", "position"))
	}},
	{Version: 20261010000000, Up: func(d *db.DB) error {
		return table(d, "pages", []db.Field{id(), str("slug", "150", false), str("title", "190", false),
			{Name: "status", Type: "VARCHAR", Constraint: "20", Default: "draft"}, long("sections"), str("meta_description", "300", true),
			date("created_at"), date("updated_at")}, []string{"id"}, unique("pages_slug", "slug"))
	}},
	{Version: 20261011000000, Up: func(d *db.DB) error {
		return grant(d, "admin", "menus.view", "menus.create", "menus.edit", "menus.delete", "pages.view", "pages.create", "pages.edit", "pages.delete")
	}},
}

// Migrate = "php index.php console migrate".
func Migrate(d *db.DB) error {
	return d.Migrate(append([]db.Migration(nil), Migrations...))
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
