package application

import (
	"net/http"
	"strings"
	"time"

	"github.com/godzam/ci3go/system/core"
)

func timeNow() time.Time { return time.Now() }

type MenuItem struct {
	Section, Label, Icon, URL, Permission string
	Super, Active, External               bool
	Children                              []MenuItem
}

// BaseMenu = config/menu.php. Aplikasi boleh menambah item.
var BaseMenu = []MenuItem{
	{Label: "Dashboard", Icon: "bi-speedometer2", URL: "dashboard"},
	{Section: "Akses"},
	{Label: "Pengguna", Icon: "bi-people", URL: "admin/users", Permission: "users.view"},
	{Label: "Role", Icon: "bi-shield-lock", URL: "admin/roles", Permission: "roles.view"},
	{Section: "Konten"},
	{Label: "Halaman", Icon: "bi-file-earmark-richtext", URL: "admin/pages", Permission: "pages.view"},
	{Label: "Menu builder", Icon: "bi-list", URL: "admin/menus", Permission: "menus.view"},
	{Section: "Sistem"},
	{Label: "Pengaturan", Icon: "bi-gear", URL: "admin/settings", Permission: "settings.manage"},
	{Label: "Keamanan login", Icon: "bi-shield-exclamation", URL: "admin/security", Permission: "security.view"},
	{Label: "Audit log", Icon: "bi-clock-history", URL: "admin/audit", Permission: "audit.view"},
	{Label: "Generator", Icon: "bi-magic", URL: "admin/generator", Super: true},
}

func visibleMenu(c *core.Context, items []MenuItem) []MenuItem {
	var out []MenuItem
	for _, m := range items {
		if m.Section == "" {
			if (m.Super && !isSuper(c)) || (m.Permission != "" && !Can(c, m.Permission)) {
				continue
			}
			m.Children = visibleMenu(c, m.Children)
			u := strings.Trim(m.URL, "/")
			m.Active = u != "" && (c.Path == u || strings.HasPrefix(c.Path, u+"/"))
			for _, ch := range m.Children {
				m.Active = m.Active || ch.Active
			}
			if m.URL != "" && !strings.Contains(m.URL, ":") && !strings.HasPrefix(m.URL, "#") {
				m.URL = c.SiteURL(m.URL)
			} else {
				m.External = strings.HasPrefix(m.URL, "http")
			}
		}
		out = append(out, m)
	}
	// judul bagian tanpa isi dibuang
	var clean []MenuItem
	for i, m := range out {
		if m.Section != "" && (i+1 == len(out) || out[i+1].Section != "") {
			continue
		}
		clean = append(clean, m)
	}
	return clean
}

func menuItems(c *core.Context) []MenuItem {
	items := append([]MenuItem{}, BaseMenu...)
	items = append(items, builtMenu(c)...)
	if mods := modules(c); len(mods) > 0 {
		items = append(items, MenuItem{Section: "Modul"})
		for _, m := range mods {
			items = append(items, MenuItem{Label: m.Title, Icon: m.Icon, URL: "admin/c/" + m.Slug, Permission: m.Slug + ".view"})
		}
	}
	return visibleMenu(c, items)
}

func shared(c *core.Context) map[string]any {
	v := loadSettings(c)
	public := map[string]string{}
	for k, x := range v {
		if !strings.Contains(k, "secret") {
			public[k] = x
		}
	}
	var points []string
	for _, p := range strings.Split(v["auth_points"], "\n") {
		if p = strings.TrimSpace(p); p != "" && len(points) < 5 {
			points = append(points, p)
		}
	}
	out := map[string]any{"S": public, "ThemeCSS": themeCSS(v), "Me": currentUser(c), "AuthPoints": points, "AuthImage": authImage(c), "Year": time.Now().Year(),
		"Title": v["app_name"]}
	if c.Layout == "" && currentUser(c) != nil {
		out["Menu"] = menuItems(c)
	}
	if !c.App.Production {
		var total time.Duration
		for _, q := range c.Queries {
			total += q.Time
		}
		out["Dev"] = map[string]any{"Queries": c.Queries, "QueryTime": total, "Total": time.Since(c.Started).Round(time.Microsecond)}
	}
	return out
}

func errorPage(c *core.Context, code int, message string) bool {
	defer func() { c.Layout = "" }()
	c.Layout = "public"
	c.Status(code)
	c.View("errors/error", map[string]any{"Title": http.StatusText(code), "Code": code, "Message": message})
	return true
}

func dashboard(c *core.Context) {
	count := func(t string) int64 {
		n, err := c.DB.New().CountAllResults(t)
		c.Check(err)
		return n
	}
	c.View("dashboard/index", map[string]any{"Title": "Dashboard", "Users": count("users"), "Roles": count("roles"),
		"Modules": visibleModules(c), "CanAudit": Can(c, "audit.view")})
}
