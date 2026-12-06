package users

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

func users(c *core.Context) {
	l := application.NewList(c, c.DB.From("users").Select("id", "name", "email", "role", "created_at"), "admin/users",
		[]string{"name", "email", "role"}, []string{"id", "name", "email", "role", "created_at"}, "id", "desc")
	c.View("users/index", map[string]any{"Title": "Pengguna", "L": l, "Roles": application.RoleRows(c), "CanAssign": application.Can(c, "users.assign_role")})
}

// assignmentBlocker = App\Auth\RoleRules::assignmentBlocker, ditambah larangan memberi izin yang tidak dimiliki.
func assignmentBlocker(c *core.Context, target db.Row, role db.Row) string {
	me, newRole := application.CurrentUser(c), role.String("slug")
	if newRole == target.String("role") {
		return ""
	}
	targetSuper, newSuper := target.String("role") == "super_admin", newRole == "super_admin"
	if (targetSuper || newSuper) && !application.IsSuper(c) {
		return "Hanya super admin yang boleh memberi atau mengubah role super admin."
	}
	if me.String("id") == target.String("id") && !application.IsSuper(c) {
		return "Anda tidak bisa mengubah role sendiri."
	}
	if targetSuper && !newSuper {
		n, err := c.DB.Where("role", "super_admin").CountAllResults("users")
		c.Check(err)
		if n <= 1 {
			return "Harus selalu ada minimal satu super admin."
		}
	}
	if !application.IsSuper(c) {
		for _, p := range append(application.RolePermissions(c, role["id"]), application.PermissionsOfSlug(c, target.String("role"))...) {
			if !application.Can(c, p) {
				return "Role tersebut punya izin yang tidak Anda miliki."
			}
		}
	}
	return ""
}

func userRole(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	target, err := c.DB.Where("id", c.Arg(0)).Row("users")
	c.Check(err)
	role := application.FindRole(c, "slug", c.Post("role"))
	if target == nil || role == nil {
		c.Abort(404, "Pengguna atau role tidak ditemukan.")
		return
	}
	if why := assignmentBlocker(c, target, role); why != "" {
		c.Abort(403, why)
		return
	}
	_, err = c.DB.Where("id", target["id"]).Update("users", db.Row{"role": role.String("slug"), "updated_at": helpers.Now()})
	c.Check(err)
	application.LogUpdate(c, "users", target.String("id"), target.String("email"), map[string]any{"role": target.String("role")}, map[string]any{"role": role.String("slug")})
	c.Session.SetFlashdata("success", "Role diperbarui.")
	c.Redirect("admin/users")
}
