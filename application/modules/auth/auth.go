package auth

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
	"strings"
)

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

func loginSubjects(c *core.Context, u db.Row) []application.Subject {
	s := []application.Subject{{Kind: "ip", Key: c.IPAddress()}}
	if u != nil {
		s = append(s, application.Subject{Kind: "user", Key: u.String("id")})
	}
	return s
}

func verificationRequired(c *core.Context) bool {
	return application.On(c, "email_verification_enabled")
}

func login(c *core.Context) {
	if application.CurrentUser(c) != nil {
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
		application.TurnstileData(c, "login", data)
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
	if why := application.TurnstileProblem(c, "login"); why != "" {
		show(422, why, nil)
		return
	}
	u := application.UserByEmail(c, email)
	subjects := loginSubjects(c, u)
	if left := application.BlockedFor(c, subjects); left > 0 {
		show(429, "Terlalu banyak percobaan gagal. Coba lagi sekitar "+application.Human(left)+" lagi.", nil)
		return
	}
	hash := application.DummyHash
	if u != nil {
		hash = u.String("password")
	}
	if !helpers.PasswordVerify(password, hash) || u == nil {
		application.RecordFailure(c, subjects, email)
		show(401, "Email atau password salah.", nil)
		return
	}
	application.ClearLocks(c, subjects)
	if verificationRequired(c) && u["email_verified_at"] == nil {
		show(403, "Konfirmasi dulu email Anda lewat tautan yang kami kirim.", map[string]any{"Unverified": u.String("email")})
		return
	}
	application.LogInAs(c, u)
	application.LogEvent(c, "login", "auth", u.String("id"), application.Who(u), nil)
}

func register(c *core.Context) {
	if application.CurrentUser(c) != nil {
		c.Redirect("dashboard")
		return
	}
	show := func(status int, errs []string, values map[string]string) {
		c.Status(status)
		data := map[string]any{"Errors": errs, "Values": values}
		application.TurnstileData(c, "register", data)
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
	errs := application.ErrorList(v.Errors)
	if len(c.Post("password")) > 72 {
		errs, ok = append(errs, "Password maksimal 72 byte."), false
	}
	if !ok {
		show(422, errs, v.Values)
		return
	}
	if why := application.TurnstileProblem(c, "register"); why != "" {
		show(422, []string{why}, v.Values)
		return
	}
	role := application.DefaultRole(c)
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
	u := application.UserByID(c, uid)
	application.LogCreate(c, "users", u.String("id"), application.Who(u), map[string]any{"name": u.String("name"), "email": u.String("email"), "role": role})
	if verify {
		message := "Tautan konfirmasi dikirim ke " + u.String("email") + "."
		if !sendVerification(c, u) {
			message = "Akun dibuat, tetapi email konfirmasi gagal dikirim. Coba kirim ulang."
		}
		notice(c, "Cek email Anda", message, u.String("email"))
		return
	}
	application.LogInAs(c, u)
}

func logout(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	if u := application.CurrentUser(c); u != nil {
		application.LogEvent(c, "logout", "auth", u.String("id"), application.Who(u), nil)
	}
	c.Session.Destroy()
	c.Redirect("login")
}
