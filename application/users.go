package application

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
)

func roleRows(c *core.Context) []db.Row {
	rows, err := c.DB.New().OrderBy("id").Get("roles")
	c.Check(err)
	return rows
}

func findRole(c *core.Context, field string, v any) db.Row {
	r, err := c.DB.Where(field, v).Row("roles")
	c.Check(err)
	return r
}

func rolePermissions(c *core.Context, id any) []string {
	rows, err := c.DB.Where("role_id", id).Get("role_permissions")
	c.Check(err)
	out := []string{}
	for _, r := range rows {
		out = append(out, r.String("permission"))
	}
	slices.Sort(out)
	return out
}

func users(c *core.Context) {
	l := list(c, c.DB.From("users").Select("id", "name", "email", "role", "created_at"), "admin/users",
		[]string{"name", "email", "role"}, []string{"id", "name", "email", "role", "created_at"}, "id", "desc")
	c.View("admin/users", map[string]any{"Title": "Pengguna", "L": l, "Roles": roleRows(c), "CanAssign": Can(c, "users.assign_role")})
}

// assignmentBlocker = App\Auth\RoleRules::assignmentBlocker, ditambah larangan memberi izin yang tidak dimiliki.
func assignmentBlocker(c *core.Context, target db.Row, role db.Row) string {
	me, newRole := currentUser(c), role.String("slug")
	if newRole == target.String("role") {
		return ""
	}
	targetSuper, newSuper := target.String("role") == "super_admin", newRole == "super_admin"
	if (targetSuper || newSuper) && !isSuper(c) {
		return "Hanya super admin yang boleh memberi atau mengubah role super admin."
	}
	if me.String("id") == target.String("id") && !isSuper(c) {
		return "Anda tidak bisa mengubah role sendiri."
	}
	if targetSuper && !newSuper {
		n, err := c.DB.Where("role", "super_admin").CountAllResults("users")
		c.Check(err)
		if n <= 1 {
			return "Harus selalu ada minimal satu super admin."
		}
	}
	if !isSuper(c) {
		for _, p := range append(rolePermissions(c, role["id"]), permissionsOfSlug(c, target.String("role"))...) {
			if !Can(c, p) {
				return "Role tersebut punya izin yang tidak Anda miliki."
			}
		}
	}
	return ""
}

func permissionsOfSlug(c *core.Context, slug string) []string {
	if r := findRole(c, "slug", slug); r != nil {
		return rolePermissions(c, r["id"])
	}
	return nil
}

func userRole(c *core.Context) {
	if !post(c) {
		return
	}
	target, err := c.DB.Where("id", c.Arg(0)).Row("users")
	c.Check(err)
	role := findRole(c, "slug", c.Post("role"))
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
	logUpdate(c, "users", target.String("id"), target.String("email"), map[string]any{"role": target.String("role")}, map[string]any{"role": role.String("slug")})
	c.Session.SetFlashdata("success", "Role diperbarui.")
	c.Redirect("admin/users")
}

func roles(c *core.Context) {
	type item struct {
		R     db.Row
		Users int64
		Perms int
	}
	var out []item
	for _, r := range roleRows(c) {
		n, err := c.DB.Where("role", r.String("slug")).CountAllResults("users")
		c.Check(err)
		out = append(out, item{r, n, len(rolePermissions(c, r["id"]))})
	}
	c.View("admin/roles", map[string]any{"Title": "Role", "Items": out, "CanCreate": Can(c, "roles.create"),
		"CanEdit": Can(c, "roles.edit"), "CanDelete": Can(c, "roles.delete")})
}

var roleSlugRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,49}$`)
var nonSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugFromName(name string) string {
	s := strings.Trim(nonSlugRe.ReplaceAllString(strings.ToLower(strings.TrimSpace(name)), "_"), "_")
	if s != "" && (s[0] < 'a' || s[0] > 'z') {
		s = "role_" + s
	}
	return s[:min(len(s), 50)]
}

func roleForm(c *core.Context) {
	var role db.Row
	creating := c.Arg(0) == ""
	old := []string{}
	if !creating {
		role = findRole(c, "id", c.Arg(0))
		if role == nil {
			c.Abort(404, "Role tidak ditemukan.")
			return
		}
		if role.String("slug") == "super_admin" {
			c.Abort(403, "Role super_admin selalu punya semua izin dan tidak bisa diubah.")
			return
		}
		old = rolePermissions(c, role["id"])
	}
	values := db.Row{"name": "", "slug": "", "description": "", "is_default": 0}
	if !creating {
		values = role
	}
	picked := old
	var errs []string
	if c.IsPost() {
		values = db.Row{"name": strings.TrimSpace(c.Post("name")), "description": strings.TrimSpace(c.Post("description")), "is_default": 0, "slug": ""}
		if c.Post("is_default") != "" || (!creating && role.Int("is_default") == 1) {
			values["is_default"] = 1
		}
		if creating {
			slug := strings.TrimSpace(c.Post("slug"))
			if slug == "" {
				slug = slugFromName(values.String("name"))
			}
			values["slug"] = slug
			if slug == "super_admin" || !roleSlugRe.MatchString(slug) {
				errs = append(errs, "Key role harus 2-50 karakter huruf kecil, angka, atau _.")
			} else if findRole(c, "slug", slug) != nil {
				errs = append(errs, "Key role sudah dipakai.")
			}
		} else {
			values["slug"] = role.String("slug")
		}
		if values.String("name") == "" || utf8.RuneCountInString(values.String("name")) > 100 || utf8.RuneCountInString(values.String("description")) > 255 {
			errs = append(errs, "Nama wajib diisi (maks. 100) dan deskripsi maks. 255 karakter.")
		}
		known := allPermissions(c)
		picked = []string{}
		for _, p := range c.PostAll("permission") {
			if !slices.Contains(known, p) {
				errs = append(errs, "Izin tidak dikenal: "+p)
			}
			picked = append(picked, p)
		}
		for _, p := range old { // izin yang tidak dikenal Go (milik aplikasi PHP) dipertahankan
			if !slices.Contains(known, p) {
				picked = append(picked, p)
			}
		}
		slices.Sort(picked)
		picked = slices.Compact(picked)
		if !isSuper(c) {
			if !creating && currentUser(c).String("role") == role.String("slug") {
				errs = append(errs, "Anda tidak bisa mengubah role sendiri.")
			}
			for _, p := range known {
				if slices.Contains(old, p) != slices.Contains(picked, p) && !Can(c, p) {
					errs = append(errs, "Anda tidak boleh mengubah izin yang tidak Anda miliki: "+p)
				}
			}
			if values.Int("is_default") == 1 && (creating || role.Int("is_default") != 1) {
				for _, p := range picked {
					if !Can(c, p) {
						errs = append(errs, "Role bawaan tidak boleh punya izin di luar milik Anda.")
						break
					}
				}
			}
		}
		if len(errs) == 0 {
			row := db.Row{"name": values["name"], "description": values["description"], "is_default": values["is_default"], "updated_at": helpers.Now()}
			var id any
			if !creating {
				id = role["id"]
			}
			c.Check(c.DB.Transaction(func(tx *db.DB) error {
				if values.Int("is_default") == 1 {
					if _, err := tx.Where("is_default", 1).Update("roles", db.Row{"is_default": 0}); err != nil {
						return err
					}
				}
				if creating {
					row["slug"], row["is_system"], row["created_at"] = values["slug"], 0, helpers.Now()
					n, err := tx.New().InsertReturning("roles", row, "id")
					if err != nil {
						return err
					}
					id = n
				} else if _, err := tx.Where("id", id).Update("roles", row); err != nil {
					return err
				}
				if len(old) > 0 {
					if _, err := tx.Where("role_id", id).Delete("role_permissions"); err != nil {
						return err
					}
				}
				for _, p := range picked {
					if _, err := tx.Insert("role_permissions", db.Row{"role_id": id, "permission": p}); err != nil {
						return err
					}
				}
				return nil
			}))
			after := map[string]any{"name": values.String("name"), "description": values.String("description"), "is_default": values.String("is_default"), "permissions": picked}
			if creating {
				logCreate(c, "roles", db.Row{"id": id}.String("id"), values.String("name"), after)
			} else {
				logUpdate(c, "roles", role.String("id"), values.String("name"),
					map[string]any{"name": role.String("name"), "description": role.String("description"), "is_default": role.String("is_default"), "permissions": old}, after)
			}
			c.Session.SetFlashdata("success", "Role disimpan.")
			c.Redirect("admin/roles")
			return
		}
		c.Status(422)
	}
	checked := map[string]bool{}
	for _, p := range picked {
		checked[p] = true
	}
	title := "Tambah role"
	if !creating {
		title = "Ubah role"
	}
	c.View("admin/role_form", map[string]any{"Title": title, "Role": values, "Creating": creating, "Groups": allGroups(c), "Checked": checked, "Errors": errs})
}

func roleDelete(c *core.Context) {
	if !post(c) {
		return
	}
	r := findRole(c, "id", c.Arg(0))
	if r == nil {
		c.Abort(404, "Role tidak ditemukan.")
		return
	}
	n, err := c.DB.Where("role", r.String("slug")).CountAllResults("users")
	c.Check(err)
	perms := rolePermissions(c, r["id"])
	why := ""
	switch {
	case r.String("slug") == "super_admin":
		why = "Role super_admin tidak bisa dihapus."
	case r.Int("is_default") == 1:
		why = "Ini role bawaan pendaftar baru. Pilih role bawaan lain dulu."
	case n > 0:
		why = "Masih ada pengguna dengan role ini."
	}
	for _, p := range perms {
		if why == "" && !Can(c, p) {
			why = "Role ini punya izin yang tidak Anda miliki."
		}
	}
	if why != "" {
		c.Session.SetFlashdata("error", why)
		c.Redirect("admin/roles")
		return
	}
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		if len(perms) > 0 {
			if _, err := tx.Where("role_id", r["id"]).Delete("role_permissions"); err != nil {
				return err
			}
		}
		_, err := tx.Where("id", r["id"]).Delete("roles")
		return err
	}))
	logDelete(c, "roles", r.String("id"), r.String("name"), map[string]any{"slug": r.String("slug"), "permissions": perms})
	c.Session.SetFlashdata("success", "Role dihapus.")
	c.Redirect("admin/roles")
}

func security(c *core.Context) {
	l := list(c, c.DB.From("login_locks"), "admin/security", []string{"subject", "type"},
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
		r["active"] = parseTime(r["locked_until"]).After(timeNow())
		r["until"] = r.String("locked_until")
		if r["locked_until"] == nil {
			r["until"] = "-"
		}
	}
	c.View("admin/security", map[string]any{"Title": "Keamanan login", "L": l, "CanUnblock": Can(c, "security.unblock")})
}

func unblock(c *core.Context) {
	if !post(c) {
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
	logEvent(c, "unblock", "security", r.String("subject"), r.String("type")+" "+r.String("subject"), nil)
	c.Session.SetFlashdata("success", "Blokir dibuka.")
	c.Redirect("admin/security")
}
