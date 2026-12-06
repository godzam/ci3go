package crud

import (
	"strings"

	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

// permissionGroups = izin tiap modul CRUD yang tersimpan di database.
func permissionGroups(c *core.Context) []application.PermGroup {
	var out []application.PermGroup
	for _, m := range Modules(c) {
		g := application.PermGroup{Key: m.Slug, Label: m.Title}
		for _, p := range m.permissions() {
			g.Perms = append(g.Perms, application.Perm{Key: p, Label: strings.TrimPrefix(p, m.Slug+".")})
		}
		out = append(out, g)
	}
	return out
}

// menuItems = bagian "Modul" di sidebar.
func menuItems(c *core.Context) []application.MenuItem {
	mods := Modules(c)
	if len(mods) == 0 {
		return nil
	}
	items := []application.MenuItem{{Section: "Modul"}}
	for _, m := range mods {
		items = append(items, application.MenuItem{Label: m.Title, Icon: m.Icon, URL: "admin/c/" + m.Slug, Permission: m.Slug + ".view"})
	}
	return items
}
