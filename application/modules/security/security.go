package security

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
)

func security(c *core.Context) {
	l := application.NewList(c, c.DB.From("login_locks"), "admin/security", []string{"subject", "type"},
		[]string{"id", "type", "subject", "fails", "strikes", "locked_until"}, "id", "desc")
	for _, r := range l.Rows {
		r["who"] = r.String("subject")
		if r.String("type") == "user" {
			u, err := c.DB.Where("id", r.String("subject")).Row("users")
			c.Check(err)
			if u != nil {
				r["who"] = u.String("email")
			}
		}
		r["active"] = application.ParseTime(r["locked_until"]).After(application.TimeNow())
		r["until"] = r.String("locked_until")
		if r["locked_until"] == nil {
			r["until"] = "-"
		}
	}
	c.View("security/index", map[string]any{"Title": "Keamanan login", "L": l, "CanUnblock": application.Can(c, "security.unblock")})
}

func unblock(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	r, err := c.DB.Where("id", c.Arg(0)).Row("login_locks")
	c.Check(err)
	if r == nil {
		c.Abort(404, "Data tidak ditemukan.")
		return
	}
	_, err = c.DB.Where("id", r["id"]).Delete("login_locks")
	c.Check(err)
	application.LogEvent(c, "unblock", "security", r.String("subject"), r.String("type")+" "+r.String("subject"), nil)
	c.Session.SetFlashdata("success", "Blokir dibuka.")
	c.Redirect("admin/security")
}
