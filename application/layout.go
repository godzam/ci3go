package application

import (
	"github.com/godzam/ci3go/system/core"
	"net/http"
	"strings"
	"time"
)

func TimeNow() time.Time { return time.Now() }

type MenuItem struct {
	Section, Label, Icon, URL, Permission string
	Super, Active, External               bool
	Children                              []MenuItem
}

func visibleMenu(c *core.Context, items []MenuItem) []MenuItem {
	var out []MenuItem
	for _, m := range items {
		if m.Section == "" {
			if (m.Super && !IsSuper(c)) || (m.Permission != "" && !Can(c, m.Permission)) {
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
	var items, late []MenuItem
	for _, m := range Modules() {
		items = append(items, m.Menu...)
		if m.MenuFunc != nil {
			late = append(late, m.MenuFunc(c)...)
		}
	}
	return visibleMenu(c, groupSections(append(items, late...)))
}

// groupSections menggabungkan item dari beberapa modul yang memakai judul
// bagian sama (mis. "Modul") di bawah satu judul, memakai urutan kemunculan pertama.
func groupSections(items []MenuItem) []MenuItem {
	type group struct {
		head  *MenuItem
		items []MenuItem
	}
	groups := []*group{{}}
	index := map[string]*group{}
	cur := groups[0]
	for _, m := range items {
		if m.Section == "" {
			cur.items = append(cur.items, m)
			continue
		}
		if g, ok := index[m.Section]; ok {
			cur = g
			continue
		}
		head := m
		cur = &group{head: &head}
		index[m.Section] = cur
		groups = append(groups, cur)
	}
	var out []MenuItem
	for _, g := range groups {
		if g.head != nil {
			out = append(out, *g.head)
		}
		out = append(out, g.items...)
	}
	return out
}

func shared(c *core.Context) map[string]any {
	v := LoadSettings(c)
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
	out := map[string]any{"S": public, "ThemeCSS": themeCSS(v), "Me": CurrentUser(c), "AuthPoints": points, "AuthImage": authImage(c), "Year": time.Now().Year(),
		"Title": v["app_name"]}
	if c.Layout == "" && CurrentUser(c) != nil {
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
