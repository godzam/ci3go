package menus

import (
	"github.com/godzam/ci3go/application"
	db "github.com/godzam/ci3go/system/database"
)

var menusMigrations = []db.Migration{
	{Version: 20261009000000, Up: func(d *db.DB) error {
		if err := application.Table(d, "menus", []db.Field{application.ID(), application.Ref("parent_id", true), {Name: "type", Type: "VARCHAR", Constraint: "20", Default: "link"},
			application.Str("label", "120", false), application.Str("icon", "60", true), application.Str("url", "255", true), application.Str("permission", "100", true),
			application.Flag("super_admin", 0), {Name: "position", Type: "INT", Unsigned: true, Default: 0}, application.Flag("is_active", 1), application.Date("created_at"), application.Date("updated_at")},
			[]string{"id"}, application.Key("menus_parent_id", "parent_id"), application.Key("menus_position", "position")); err != nil {
			return err
		}
		return application.Grant(d, "admin", "menus.view", "menus.create", "menus.edit", "menus.delete")
	}},
}
