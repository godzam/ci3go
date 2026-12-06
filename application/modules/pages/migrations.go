package pages

import (
	"github.com/godzam/ci3go/application"
	db "github.com/godzam/ci3go/system/database"
)

var pagesMigrations = []db.Migration{
	{Version: 20261010000000, Up: func(d *db.DB) error {
		if err := application.Table(d, "pages", []db.Field{application.ID(), application.Str("slug", "150", false), application.Str("title", "190", false),
			{Name: "status", Type: "VARCHAR", Constraint: "20", Default: "draft"}, application.Long("sections"), application.Str("meta_description", "300", true),
			application.Date("created_at"), application.Date("updated_at")}, []string{"id"}, application.Unique("pages_slug", "slug")); err != nil {
			return err
		}
		return application.Grant(d, "admin", "pages.view", "pages.create", "pages.edit", "pages.delete")
	}},
}
