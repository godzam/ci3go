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

	a.Controller("settings/admin_settings", core.Methods{"index": require("settings.manage", settingsPage)})
	a.Controller("generator/module_generator", core.Methods{"index": superOnly(generator), "delete": superOnly(generatorDelete)})
	a.Controller("crud/crud", core.Methods{"index": requireLogin(crudIndex), "form": requireLogin(crudForm),
		"delete": requireLogin(crudDelete), "export": requireLogin(crudExport)})
	a.Controller("example/example", core.Methods{"index": example})
	a.Shared = shared

	a.Route("admin/settings", "settings/admin_settings/index")
	a.Route("admin/generator", "generator/module_generator/index")
	a.Route("admin/generator/delete/([a-z][a-z0-9_]*)", "generator/module_generator/delete/$1")
	a.Route("admin/c/([a-z][a-z0-9_]*)", "crud/crud/index/$1")
	a.Route("admin/c/([a-z][a-z0-9_]*)/form", "crud/crud/form/$1")
	a.Route("admin/c/([a-z][a-z0-9_]*)/form/(:num)", "crud/crud/form/$1/$2")
	a.Route("admin/c/([a-z][a-z0-9_]*)/delete/(:num)", "crud/crud/delete/$1/$2")
	a.Route("admin/c/([a-z][a-z0-9_]*)/export", "crud/crud/export/$1")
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
