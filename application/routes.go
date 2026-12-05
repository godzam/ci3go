package application

import (
	"html/template"

	"github.com/godzam/ci3go/system/core"
)

func htmlSafe(s string) template.HTML { return template.HTML(s) }

// Register = config/routes.php + daftar controller.
func Register(a *core.App) {
	a.Controller("welcome", core.Methods{"index": func(c *core.Context) { c.Redirect("dashboard") }})
	a.Controller("health", core.Methods{"index": health})
	a.Controller("auth/auth", core.Methods{"login": login, "register": register,
		"logout": func(c *core.Context) {
			if !c.IsPost() {
				c.Abort(405, "Gunakan POST.")
				return
			}
			logout(c)
		}})
	a.Controller("dashboard/dashboard", core.Methods{"index": requireLogin(dashboard)})
	a.Controller("users/users", core.Methods{"index": require("users.view", users), "role": require("users.assign_role", userRole)})
	a.Controller("roles/roles", core.Methods{"index": require("roles.view", roles), "edit": require("roles.edit", roleEdit)})
	a.Controller("audit/audit_log", core.Methods{"index": require("audit.view", auditLog)})
	a.Controller("security/login_security", core.Methods{"index": require("security.view", security), "unblock": require("security.unblock", unblock)})

	a.Route("default_controller", "welcome")
	a.Route("login", "auth/auth/login")
	a.Route("register", "auth/auth/register")
	a.Route("logout", "auth/auth/logout")
	a.Route("admin/users", "users/users/index")
	a.Route("admin/users/role/(:num)", "users/users/role/$1")
	a.Route("admin/roles", "roles/roles/index")
	a.Route("admin/roles/edit/(:num)", "roles/roles/edit/$1")
	a.Route("admin/audit", "audit/audit_log/index")
	a.Route("admin/security", "security/login_security/index")
	a.Route("admin/security/unblock/(:num)", "security/login_security/unblock/$1")
}
