// Package dashboard = halaman pertama setelah masuk.
package dashboard

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

func dashboard(c *core.Context) {
	count := func(t string) int64 {
		n, err := c.DB.New().CountAllResults(t)
		c.Check(err)
		return n
	}
	c.View("dashboard/index", map[string]any{"Title": "Dashboard", "Users": count("users"), "Roles": count("roles"),
		"Modules": application.MenuOf(c, "crud"), "CanAudit": application.Can(c, "audit.view")})
}
