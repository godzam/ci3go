package application

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
)

var dummyHash, _ = helpers.PasswordHash("tidak-dipakai")

// passwordMark mengikat session ke password: reset password mengakhiri session lama.
func passwordMark(u db.Row) string {
	s := sha256.Sum256([]byte(u.String("password")))
	return hex.EncodeToString(s[:8])
}

func authView(c *core.Context, view, title string, data map[string]any) {
	c.Layout = "auth"
	if data == nil {
		data = map[string]any{}
	}
	data["Title"] = title
	c.View(view, data)
}

func notice(c *core.Context, title, message, resend string) {
	authView(c, "auth/notice", title, map[string]any{"Message": message, "Resend": resend})
}

func logInAs(c *core.Context, u db.Row) {
	target := c.Session.Userdata("redirect_after_login")
	c.Session.Regenerate()
	c.Session.UnsetUserdata("_csrf")
	c.Session.UnsetUserdata("redirect_after_login")
	c.Session.SetUserdata("user_id", u.String("id"))
	c.Session.SetUserdata("pw", passwordMark(u))
	cacheSet(c, "user:"+u.String("id"), u)
	delete(c.Cache, "perms")
	if target == "" || strings.Contains(target, ":") || strings.Contains(target, `\`) || strings.HasPrefix(target, "/") {
		target = "dashboard"
	}
	c.Redirect(target)
}

func who(u db.Row) string { return u.String("name") + " (" + u.String("email") + ")" }

func userByEmail(c *core.Context, email string) db.Row {
	u, err := c.DB.Where("email", email).Row("users")
	c.Check(err)
	if u == nil && email != strings.ToLower(email) {
		u, err = c.DB.Where("email", strings.ToLower(email)).Row("users")
		c.Check(err)
	}
	return u
}

func userByID(c *core.Context, id any) db.Row {
	u, err := c.DB.Where("id", id).Row("users")
	c.Check(err)
	return u
}

func human(d time.Duration) string {
	m := int((d + time.Minute - 1) / time.Minute)
	if m >= 120 {
		return fmt.Sprintf("%d jam", (m+59)/60)
	}
	return fmt.Sprintf("%d menit", max(m, 1))
}

func loginSubjects(c *core.Context, u db.Row) []subject {
	s := []subject{{"ip", c.IPAddress()}}
	if u != nil {
		s = append(s, subject{"user", u.String("id")})
	}
	return s
}

func verificationRequired(c *core.Context) bool { return on(c, "email_verification_enabled") }

func login(c *core.Context) {
	if currentUser(c) != nil {
		c.Redirect("dashboard")
		return
	}
	email := strings.TrimSpace(c.Post("email"))
	show := func(status int, message string, extra map[string]any) {
		c.Status(status)
		data := map[string]any{"Message": message, "Email": email}
		for k, v := range extra {
			data[k] = v
		}
		turnstileData(c, "login", data)
		authView(c, "auth/login", "Masuk", data)
	}
	if !c.IsPost() {
		show(200, "", nil)
		return
	}
	password := c.Post("password")
	if email == "" || password == "" {
		show(422, "Email dan password wajib diisi.", nil)
		return
	}
	if why := turnstileProblem(c, "login"); why != "" {
		show(422, why, nil)
		return
	}
	u := userByEmail(c, email)
	subjects := loginSubjects(c, u)
	if left := blockedFor(c, subjects); left > 0 {
		show(429, "Terlalu banyak percobaan gagal. Coba lagi sekitar "+human(left)+" lagi.", nil)
		return
	}
	hash := dummyHash
	if u != nil {
		hash = u.String("password")
	}
	if !helpers.PasswordVerify(password, hash) || u == nil {
		recordFailure(c, subjects, email)
		show(401, "Email atau password salah.", nil)
		return
	}
	clearLocks(c, subjects)
	if verificationRequired(c) && u["email_verified_at"] == nil {
		show(403, "Konfirmasi dulu email Anda lewat tautan yang kami kirim.", map[string]any{"Unverified": u.String("email")})
		return
	}
	logInAs(c, u)
	logEvent(c, "login", "auth", u.String("id"), who(u), nil)
}

func register(c *core.Context) {
	if currentUser(c) != nil {
		c.Redirect("dashboard")
		return
	}
	show := func(status int, errs []string, values map[string]string) {
		c.Status(status)
		data := map[string]any{"Errors": errs, "Values": values}
		turnstileData(c, "register", data)
		authView(c, "auth/register", "Daftar", data)
	}
	if !c.IsPost() {
		show(200, nil, map[string]string{})
		return
	}
	v := libraries.NewValidation(c.DB, c.Post).
		SetRules("name", "Nama", "trim|required|min_length[2]|max_length[100]").
		SetRules("email", "Email", "trim|required|valid_email|max_length[190]|is_unique[users.email]").
		SetRules("password", "Password", "required|min_length[8]").
		SetRules("password_confirm", "Konfirmasi password", "required|matches[password]")
	ok, err := v.Run()
	c.Check(err)
	errs := errorList(v.Errors)
	if len(c.Post("password")) > 72 {
		errs, ok = append(errs, "Password maksimal 72 byte."), false
	}
	if !ok {
		show(422, errs, v.Values)
		return
	}
	if why := turnstileProblem(c, "register"); why != "" {
		show(422, []string{why}, v.Values)
		return
	}
	role := defaultRole(c)
	hash, err := helpers.PasswordHash(c.Post("password"))
	c.Check(err)
	verify := verificationRequired(c)
	row := db.Row{"name": v.Values["name"], "email": v.Values["email"], "password": hash, "role": role,
		"email_verified_at": helpers.Now(), "created_at": helpers.Now(), "updated_at": helpers.Now()}
	if verify {
		row["email_verified_at"] = nil
	}
	uid, err := c.DB.New().InsertReturning("users", row, "id")
	c.Check(err)
	u := userByID(c, uid)
	logCreate(c, "users", u.String("id"), who(u), map[string]any{"name": u.String("name"), "email": u.String("email"), "role": role})
	if verify {
		message := "Tautan konfirmasi dikirim ke " + u.String("email") + "."
		if !sendVerification(c, u) {
			message = "Akun dibuat, tetapi email konfirmasi gagal dikirim. Coba kirim ulang."
		}
		notice(c, "Cek email Anda", message, u.String("email"))
		return
	}
	logInAs(c, u)
}

func defaultRole(c *core.Context) string {
	if r := findRole(c, "is_default", 1); r != nil {
		return r.String("slug")
	}
	return "user"
}

func errorList(m map[string]string) []string {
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

func validPassword(c *core.Context) []string {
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

func logout(c *core.Context) {
	if !post(c) {
		return
	}
	if u := currentUser(c); u != nil {
		logEvent(c, "logout", "auth", u.String("id"), who(u), nil)
	}
	c.Session.Destroy()
	c.Redirect("login")
}
