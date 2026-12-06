package application

import (
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"slices"
)

func RoleRows(c *core.Context) []db.Row {
	rows, err := c.DB.New().OrderBy("id").Get("roles")
	c.Check(err)
	return rows
}

func FindRole(c *core.Context, field string, v any) db.Row {
	r, err := c.DB.Where(field, v).Row("roles")
	c.Check(err)
	return r
}

func RolePermissions(c *core.Context, id any) []string {
	rows, err := c.DB.Where("role_id", id).Get("role_permissions")
	c.Check(err)
	out := []string{}
	for _, r := range rows {
		out = append(out, r.String("permission"))
	}
	slices.Sort(out)
	return out
}

func PermissionsOfSlug(c *core.Context, slug string) []string {
	if r := FindRole(c, "slug", slug); r != nil {
		return RolePermissions(c, r["id"])
	}
	return nil
}
