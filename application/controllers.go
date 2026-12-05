package application

import (
	"slices"
	"strconv"
	"strings"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"github.com/godzam/ci3go/system/libraries"
)

var dummyHash, _ = helpers.PasswordHash("tidak-dipakai")

func login(c *core.Context) {
	if currentUser(c) != nil {
		c.Redirect("dashboard")
		return
	}
	if !c.IsPost() {
		c.View("auth/login", nil)
		return
	}
	email := strings.TrimSpace(c.Post("email"))
	u, err := c.DB.Where("email", email).Row("users")
	c.Check(err)
	subjects := []subject{{"ip", c.IPAddress()}}
	hash := dummyHash
	if u != nil {
		subjects = append(subjects, subject{"user", u.String("id")})
		hash = u.String("password")
	}
	if blocked(c, subjects) {
		c.Status(429)
		c.View("auth/login", map[string]any{"Message": "Terlalu banyak percobaan. Coba lagi nanti.", "Email": email})
		return
	}
	if !helpers.PasswordVerify(c.Post("password"), hash) || u == nil {
		recordFailure(c, subjects)
		c.Status(401)
		c.View("auth/login", map[string]any{"Message": "Email atau password salah.", "Email": email})
		return
	}
	for _, s := range subjects {
		_, err := c.DB.Where("type", s.kind).Where("subject", s.id).Delete("login_locks")
		c.Check(err)
	}
	c.Session.Regenerate()
	c.Session.UnsetUserdata("_csrf")
	c.Session.SetUserdata("user_id", u.String("id"))
	audit(c, "login", "auth", u.String("id"), email)
	c.Redirect("dashboard")
}

func register(c *core.Context) {
	if !c.IsPost() {
		c.View("auth/register", map[string]any{"Values": map[string]string{}})
		return
	}
	v := libraries.NewValidation(c.DB, c.Post).
		SetRules("name", "Nama", "trim|required|max_length[100]").
		SetRules("email", "Email", "trim|required|valid_email|max_length[190]|is_unique[users.email]").
		SetRules("password", "Password", "required|min_length[8]|max_length[72]").
		SetRules("password_confirm", "Konfirmasi password", "required|matches[password]")
	ok, err := v.Run()
	c.Check(err)
	if !ok {
		c.Status(422)
		c.View("auth/register", map[string]any{"Errors": v.Errors, "Values": v.Values})
		return
	}
	role := "user"
	r, err := c.DB.Where("is_default", 1).Row("roles")
	c.Check(err)
	if r != nil {
		role = r.String("slug")
	}
	c.Check(CreateUser(c.DB, v.Values["name"], v.Values["email"], c.Post("password"), role))
	c.Session.SetFlashdata("success", "Akun dibuat. Silakan masuk.")
	c.Redirect("login")
}

func logout(c *core.Context) {
	c.Session.Destroy()
	c.Redirect("login")
}

func dashboard(c *core.Context) {
	c.View("dashboard/index", map[string]any{"User": currentUser(c), "IsUsers": Can(c, "users.view"),
		"IsRoles": Can(c, "roles.view"), "IsSettings": Can(c, "settings.manage"),
		"IsSuper": currentUser(c).String("role") == "super_admin", "Modules": visibleModules(c), "IsSecurity": Can(c, "security.view"), "IsAudit": Can(c, "audit.view")})
}

const perPage = 20

func list(c *core.Context, table string, cols []string, search string) {
	page, _ := strconv.Atoi(c.Get("page"))
	page = max(page, 1)
	q := c.DB.From(table).Select(cols...)
	if s := c.Get("q"); s != "" && search != "" {
		q.Like(search, s)
	}
	total, err := q.CountAllResults()
	c.Check(err)
	rows, err := q.OrderBy("id", "desc").Limit(perPage, (page-1)*perPage).Get()
	c.Check(err)
	c.Data = map[string]any{"Rows": rows, "Pages": htmlSafe(libraries.Pagination(c.SiteURL("admin/"+c.Data["Slug"].(string)), int(total), perPage, page))}
}

func users(c *core.Context) {
	c.Data = map[string]any{"Slug": "users"}
	list(c, "users", []string{"id", "name", "email", "role"}, "email")
	roles, err := c.DB.New().OrderBy("id").Get("roles")
	c.Check(err)
	c.View("admin/users", map[string]any{"Roles": roles, "CanAssign": Can(c, "users.assign_role")})
}

func userRole(c *core.Context) {
	if !c.IsPost() {
		c.Abort(405, "Gunakan POST.")
		return
	}
	target, err := c.DB.Where("id", c.Arg(0)).Row("users")
	c.Check(err)
	role := c.Post("role")
	if target == nil || !validRole(c, role) {
		c.Abort(404, "Pengguna atau role tidak ditemukan.")
		return
	}
	me := currentUser(c)
	if me.String("role") != "super_admin" && (role == "super_admin" || target.String("role") == "super_admin") {
		c.Abort(403, "Hanya super admin yang boleh mengubah super admin.")
		return
	}
	if target.String("id") == me.String("id") {
		c.Abort(403, "Tidak bisa mengubah role sendiri.")
		return
	}
	// tidak boleh memberi role yang izinnya melebihi milik pemberi
	granted, err := c.DB.From("roles r").Select("p.permission").Join("role_permissions p", "p.role_id = r.id").Where("r.slug", role).Get()
	c.Check(err)
	for _, g := range granted {
		if !Can(c, g.String("permission")) {
			c.Abort(403, "Role tersebut punya izin yang tidak Anda miliki.")
			return
		}
	}
	_, err = c.DB.Where("id", target["id"]).Update("users", db.Row{"role": role, "updated_at": helpers.Now()})
	c.Check(err)
	audit(c, "update", "users", target.String("id"), target.String("email")+" -> "+role)
	c.Session.SetFlashdata("success", "Role diperbarui.")
	c.Redirect("admin/users")
}

func roles(c *core.Context) {
	rows, err := c.DB.New().OrderBy("id").Get("roles")
	c.Check(err)
	c.View("admin/roles", map[string]any{"Rows": rows, "CanEdit": Can(c, "roles.edit")})
}

func roleEdit(c *core.Context) {
	role, err := c.DB.Where("id", c.Arg(0)).Row("roles")
	c.Check(err)
	if role == nil || role.String("slug") == "super_admin" {
		c.Abort(404, "Role tidak bisa diubah.")
		return
	}
	if c.IsPost() {
		me := currentUser(c)
		if me.String("role") != "super_admin" && me.String("role") == role.String("slug") {
			c.Abort(403, "Tidak bisa mengubah izin role sendiri.")
			return
		}
		picked := c.R.PostForm["permission"]
		all := allPermissions(c)
		for _, p := range picked {
			if !slices.Contains(all, p) || !Can(c, p) {
				c.Abort(403, "Izin tidak boleh diberikan.")
				return
			}
		}
		c.Check(c.DB.Transaction(func(tx *db.DB) error {
			// hanya izin yang dikelola aplikasi Go; izin modul PHP lain dibiarkan
			if _, err := tx.New().WhereIn("permission", all).Where("role_id", role["id"]).Delete("role_permissions"); err != nil {
				return err
			}
			slices.Sort(picked)
			for _, p := range slices.Compact(picked) {
				if _, err := tx.Insert("role_permissions", db.Row{"role_id": role["id"], "permission": p}); err != nil {
					return err
				}
			}
			return nil
		}))
		audit(c, "update", "roles", role.String("id"), role.String("slug"))
		c.Session.SetFlashdata("success", "Izin disimpan.")
		c.Redirect("admin/roles")
		return
	}
	have, err := c.DB.Where("role_id", role["id"]).Get("role_permissions")
	c.Check(err)
	checked := map[string]bool{}
	for _, r := range have {
		checked[r.String("permission")] = true
	}
	c.View("admin/role_edit", map[string]any{"Role": role, "All": allPermissions(c), "Checked": checked})
}

func auditLog(c *core.Context) {
	c.Data = map[string]any{"Slug": "audit"}
	list(c, "audit_logs", []string{"id", "created_at", "actor_email", "ip", "action", "entity", "label"}, "actor_email")
	c.View("admin/audit", nil)
}

func security(c *core.Context) {
	c.Data = map[string]any{"Slug": "security"}
	list(c, "login_locks", []string{"id", "type", "subject", "fails", "strikes", "locked_until"}, "subject")
	c.View("admin/security", map[string]any{"CanUnblock": Can(c, "security.unblock")})
}

func unblock(c *core.Context) {
	if !c.IsPost() {
		c.Abort(405, "Gunakan POST.")
		return
	}
	_, err := c.DB.Where("id", c.Arg(0)).Delete("login_locks")
	c.Check(err)
	audit(c, "unblock", "security", c.Arg(0), "")
	c.Redirect("admin/security")
}

func health(c *core.Context) {
	if _, err := c.DB.Query("SELECT 1"); err != nil {
		c.JSON(503, map[string]string{"status": "error"})
		return
	}
	c.JSON(200, map[string]string{"status": "ok"})
}
