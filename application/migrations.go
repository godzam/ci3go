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
func date(n string) db.Field { return db.Field{Name: n, Type: "DATETIME", Null: true} }

type table struct {
	name    string
	fields  []db.Field
	primary []string
	unique  []string
}

// Migrate membuat tabel yang belum ada, dengan skema yang sama dengan codeigniter3-new.
// Database lama yang sudah punya tabel tersebut tidak diubah.
func Migrate(d *db.DB) error {
	uid := num("role_id", false)
	uid.Unsigned = true
	actor := num("actor_id", true)
	actor.Unsigned = true
	tables := []table{
		{"users", []db.Field{id(), str("name", "255", false), str("email", "255", false), str("password", "255", false),
			{Name: "role", Type: "VARCHAR", Constraint: "50", Default: "user"}, date("created_at"), date("updated_at")}, []string{"id"}, []string{"email"}},
		{"roles", []db.Field{id(), str("slug", "50", false), str("name", "100", false), str("description", "255", true),
			num("is_system", false), num("is_default", false), date("created_at"), date("updated_at")}, []string{"id"}, []string{"slug"}},
		{"role_permissions", []db.Field{uid, str("permission", "100", false)}, []string{"role_id", "permission"}, nil},
		{"login_locks", []db.Field{id(), str("type", "10", false), str("subject", "64", false), num("fails", false), num("strikes", false),
			date("locked_until"), date("last_fail_at"), date("created_at"), date("updated_at")}, []string{"id"}, []string{"type", "subject"}},
		{"audit_logs", []db.Field{id(), date("created_at"), actor, str("actor_name", "100", true), str("actor_email", "190", true),
			str("ip", "45", true), str("action", "40", false), str("entity", "60", false), str("entity_id", "64", true),
			str("label", "190", true), {Name: "changes", Type: "TEXT", Null: true}}, []string{"id"}, nil},
		{"settings", []db.Field{str("name", "100", false), {Name: "value", Type: "TEXT", Null: true}, date("updated_at")}, []string{"name"}, nil},
		{"crud_modules", []db.Field{id(), str("slug", "30", false), str("table_name", "60", false), str("title", "60", false),
			{Name: "icon", Type: "VARCHAR", Constraint: "64", Default: "bi-table"}, {Name: "definition", Type: "TEXT"},
			date("created_at"), date("updated_at")}, []string{"id"}, []string{"slug"}},
	}
	for _, t := range tables {
		if d.TableExists(t.name) {
			continue
		}
		if err := d.CreateTable(t.name, t.fields, t.primary...); err != nil {
			return err
		}
		if t.unique != nil {
			if err := d.CreateIndex(t.name+"_unique", t.name, true, t.unique...); err != nil {
				return err
			}
		}
	}
	n, err := d.New().CountAllResults("roles")
	if err != nil || n > 0 {
		return err
	}
	for _, r := range [][]any{{"super_admin", "Super admin", 1, 0}, {"admin", "Admin", 0, 0}, {"user", "User", 0, 1}} {
		rid, err := d.New().InsertReturning("roles", db.Row{"slug": r[0], "name": r[1], "is_system": r[2], "is_default": r[3],
			"created_at": helpers.Now(), "updated_at": helpers.Now()}, "id")
		if err != nil {
			return err
		}
		if r[0] == "admin" {
			for _, p := range Permissions {
				if _, err := d.Insert("role_permissions", db.Row{"role_id": rid, "permission": p}); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// CreateUser dipakai oleh console untuk membuat pengguna pertama.
func CreateUser(d *db.DB, name, email, password, role string) error {
	h, err := helpers.PasswordHash(password)
	if err != nil {
		return err
	}
	_, err = d.Insert("users", db.Row{"name": name, "email": email, "password": h, "role": role,
		"created_at": helpers.Now(), "updated_at": helpers.Now()})
	return err
}
