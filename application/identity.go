package application

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"strings"
	"time"
	"unicode/utf8"
)

var DummyHash, _ = helpers.PasswordHash("tidak-dipakai")

// passwordMark mengikat session ke password: reset password mengakhiri session lama.
func passwordMark(u db.Row) string {
	s := sha256.Sum256([]byte(u.String("password")))
	return hex.EncodeToString(s[:8])
}

func LogInAs(c *core.Context, u db.Row) {
	target := c.Session.Userdata("redirect_after_login")
	c.Session.Regenerate()
	c.Session.UnsetUserdata("_csrf")
	c.Session.UnsetUserdata("redirect_after_login")
	c.Session.SetUserdata("user_id", u.String("id"))
	c.Session.SetUserdata("pw", passwordMark(u))
	CacheSet(c, "user:"+u.String("id"), u)
	delete(c.Cache, "perms")
	if target == "" || strings.Contains(target, ":") || strings.Contains(target, `\`) || strings.HasPrefix(target, "/") {
		target = "dashboard"
	}
	c.Redirect(target)
}

func Who(u db.Row) string { return u.String("name") + " (" + u.String("email") + ")" }

func UserByEmail(c *core.Context, email string) db.Row {
	u, err := c.DB.Where("email", email).Row("users")
	c.Check(err)
	if u == nil && email != strings.ToLower(email) {
		u, err = c.DB.Where("email", strings.ToLower(email)).Row("users")
		c.Check(err)
	}
	return u
}

func UserByID(c *core.Context, id any) db.Row {
	u, err := c.DB.Where("id", id).Row("users")
	c.Check(err)
	return u
}

func Human(d time.Duration) string {
	m := int((d + time.Minute - 1) / time.Minute)
	if m >= 120 {
		return fmt.Sprintf("%d jam", (m+59)/60)
	}
	return fmt.Sprintf("%d menit", max(m, 1))
}

func DefaultRole(c *core.Context) string {
	if r := FindRole(c, "is_default", 1); r != nil {
		return r.String("slug")
	}
	return "user"
}

func ErrorList(m map[string]string) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sortStrings(keys)
	var out []string
	for _, k := range keys {
		out = append(out, m[k])
	}
	return out
}

func ValidPassword(c *core.Context) []string {
	p := c.Post("password")
	var errs []string
	if utf8.RuneCountInString(p) < 8 || len(p) > 72 {
		errs = append(errs, "Password 8 sampai 72 karakter.")
	}
	if p != c.Post("password_confirm") {
		errs = append(errs, "Konfirmasi password tidak sama.")
	}
	return errs
}
