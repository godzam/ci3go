package application

import (
	"html/template"
	"regexp"
	"strings"

	"github.com/godzam/ci3go/system/core"
)

func htmlSafe(s string) template.HTML { return template.HTML(s) }

var imageRe = regexp.MustCompile(`^[\w\-./:%?=&~+@#]+$`)

func authImage(c *core.Context) template.HTMLAttr {
	v := setting(c, "auth_image")
	if v == "" || !imageRe.MatchString(v) {
		return ""
	}
	if !strings.HasPrefix(v, "http") && !strings.HasPrefix(v, "/") {
		v = c.SiteURL(v)
	}
	return template.HTMLAttr(`style="background-image:url('` + template.HTMLEscapeString(v) + `')"`)
}

func health(c *core.Context) {
	c.JSON(200, map[string]string{"status": "ok"})
}

// ready = /health/ready: database bisa dipakai dan migrasi sudah lengkap.
func ready(c *core.Context) {
	if c.DB == nil {
		c.JSON(503, map[string]string{"status": "unavailable"})
		return
	}
	latest := Migrations[len(Migrations)-1].Version
	r, err := c.DB.New().Row("migrations")
	if err != nil || r == nil || r.Int("version") < latest {
		c.JSON(503, map[string]string{"status": "unavailable"})
		return
	}
	c.JSON(200, map[string]string{"status": "ok"})
}

func example(c *core.Context) {
	c.Layout = "public"
	c.View("example/index", map[string]any{"Title": "HMVC", "Items": []string{"Modul example", "Controller", "View"}})
}

// Register = config/routes.php + daftar controller.
func Register(a *core.App) {
	a.Shared = shared
	a.ErrorPage = errorPage
	a.Hook(installGate(a))
	a.Controller("install/install", core.Methods{"index": install})

	a.Controller("welcome", core.Methods{"index": func(c *core.Context) { c.Redirect("dashboard") }})
	a.Controller("health", core.Methods{"index": health, "ready": ready})
	a.Controller("auth/auth", core.Methods{"login": login, "register": register, "logout": logout})
	a.Controller("auth/account", core.Methods{"forgot": forgot, "reset": reset, "verify": verifyEmail, "resend": resend})
	a.Controller("auth/google_auth", core.Methods{"login": googleLogin, "callback": googleCallback})
	a.Controller("dashboard/dashboard", core.Methods{"index": RequireLogin(dashboard)})
	a.Controller("users/users", core.Methods{"index": Require("users.view", users), "role": Require("users.assign_role", userRole)})
	a.Controller("roles/roles", core.Methods{"index": Require("roles.view", roles), "create": Require("roles.create", roleForm),
		"edit": Require("roles.edit", roleForm), "delete": Require("roles.delete", roleDelete)})
	a.Controller("audit/audit_log", core.Methods{"index": Require("audit.view", auditList), "show": Require("audit.view", auditShow)})
	a.Controller("security/login_security", core.Methods{"index": Require("security.view", security), "unblock": Require("security.unblock", unblock)})
	a.Controller("settings/admin_settings", core.Methods{"index": Require("settings.manage", settingsPage), "reset": Require("settings.manage", settingsReset)})
	a.Controller("menus/menu_builder", core.Methods{"index": Require("menus.view", menuIndex), "create": Require("menus.create", menuForm),
		"edit": Require("menus.edit", menuForm), "delete": Require("menus.delete", menuDelete), "reorder": Require("menus.edit", menuReorder)})
	a.Controller("pages/pages", core.Methods{"index": Require("pages.view", pagesIndex), "create": Require("pages.create", pageForm),
		"edit": Require("pages.edit", pageForm), "delete": Require("pages.delete", pageDelete), "view": pageView})
	a.Controller("generator/module_generator", core.Methods{"index": superOnly(generator), "create": superOnly(generatorCreate),
		"edit": superOnly(generatorEdit), "delete": superOnly(generatorDelete)})
	a.Controller("crud/crud", core.Methods{"index": RequireLogin(crudIndex), "form": RequireLogin(crudForm),
		"delete": RequireLogin(crudDelete), "export": RequireLogin(crudExport)})
	a.Controller("example/example", core.Methods{"index": example})

	routes := [][2]string{
		{"default_controller", "welcome"}, {"install", "install/install/index"}, {"health/ready", "health/ready"},
		{"login", "auth/auth/login"}, {"register", "auth/auth/register"}, {"logout", "auth/auth/logout"},
		{"forgot-password", "auth/account/forgot"}, {"reset-password/([a-f0-9]{64})", "auth/account/reset/$1"},
		{"verify-email/([a-f0-9]{64})", "auth/account/verify/$1"}, {"resend-verification", "auth/account/resend"},
		{"google/login", "auth/google_auth/login"}, {"google/callback", "auth/google_auth/callback"},
		{"admin/settings", "settings/admin_settings/index"}, {"admin/settings/reset", "settings/admin_settings/reset"},
		{"admin/users", "users/users/index"}, {"admin/users/role/(:num)", "users/users/role/$1"},
		{"admin/roles", "roles/roles/index"}, {"admin/roles/create", "roles/roles/create"},
		{"admin/roles/edit/(:num)", "roles/roles/edit/$1"}, {"admin/roles/delete/(:num)", "roles/roles/delete/$1"},
		{"admin/audit", "audit/audit_log/index"}, {"admin/audit/(:num)", "audit/audit_log/show/$1"},
		{"admin/security", "security/login_security/index"}, {"admin/security/unblock/(:num)", "security/login_security/unblock/$1"},
		{"admin/menus", "menus/menu_builder/index"}, {"admin/menus/create", "menus/menu_builder/create"},
		{"admin/menus/edit/(:num)", "menus/menu_builder/edit/$1"}, {"admin/menus/delete/(:num)", "menus/menu_builder/delete/$1"},
		{"admin/menus/reorder", "menus/menu_builder/reorder"},
		{"admin/pages", "pages/pages/index"}, {"admin/pages/create", "pages/pages/create"},
		{"admin/pages/edit/(:num)", "pages/pages/edit/$1"}, {"admin/pages/delete/(:num)", "pages/pages/delete/$1"},
		{"page/([a-z0-9][a-z0-9-]{0,149})", "pages/pages/view/$1"},
		{"admin/generator", "generator/module_generator/index"},
		{"admin/generator/create", "generator/module_generator/create"},
		{"admin/generator/edit/([a-z][a-z0-9_]*)", "generator/module_generator/edit/$1"},
		{"admin/generator/delete/([a-z][a-z0-9_]*)", "generator/module_generator/delete/$1"},
		{"admin/c/([a-z][a-z0-9_]*)", "crud/crud/index/$1"}, {"admin/c/([a-z][a-z0-9_]*)/form", "crud/crud/form/$1"},
		{"admin/c/([a-z][a-z0-9_]*)/form/(:num)", "crud/crud/form/$1/$2"},
		{"admin/c/([a-z][a-z0-9_]*)/delete/(:num)", "crud/crud/delete/$1/$2"},
		{"admin/c/([a-z][a-z0-9_]*)/export", "crud/crud/export/$1"},
		{"admin/c/([a-z][a-z0-9_]*)/export/(csv|xlsx|pdf)", "crud/crud/export/$1/$2"},
	}
	for _, r := range routes {
		a.Route(r[0], r[1])
	}
}
