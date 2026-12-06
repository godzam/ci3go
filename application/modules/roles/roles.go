package roles

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

func roles(c *core.Context) {
	type item struct {
		R     db.Row
		Users int64
		Perms int
	}
	var out []item
	for _, r := range application.RoleRows(c) {
		n, err := c.DB.Where("role", r.String("slug")).CountAllResults("users")
		c.Check(err)
		out = append(out, item{r, n, len(application.RolePermissions(c, r["id"]))})
	}
	c.View("roles/index", map[string]any{"Title": "Role", "Items": out, "CanCreate": application.Can(c, "roles.create"),
		"CanEdit": application.Can(c, "roles.edit"), "CanDelete": application.Can(c, "roles.delete")})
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
		role = application.FindRole(c, "id", c.Arg(0))
		if role == nil {
			c.Abort(404, "Role tidak ditemukan.")
			return
		}
		if role.String("slug") == "super_admin" {
			c.Abort(403, "Role super_admin selalu punya semua izin dan tidak bisa diubah.")
			return
		}
		old = application.RolePermissions(c, role["id"])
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
			} else if application.FindRole(c, "slug", slug) != nil {
				errs = append(errs, "Key role sudah dipakai.")
			}
		} else {
			values["slug"] = role.String("slug")
		}
		if values.String("name") == "" || utf8.RuneCountInString(values.String("name")) > 100 || utf8.RuneCountInString(values.String("description")) > 255 {
			errs = append(errs, "Nama wajib diisi (maks. 100) dan deskripsi maks. 255 karakter.")
		}
		known := application.AllPermissions(c)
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
		if !application.IsSuper(c) {
			if !creating && application.CurrentUser(c).String("role") == role.String("slug") {
				errs = append(errs, "Anda tidak bisa mengubah role sendiri.")
			}
			for _, p := range known {
				if slices.Contains(old, p) != slices.Contains(picked, p) && !application.Can(c, p) {
					errs = append(errs, "Anda tidak boleh mengubah izin yang tidak Anda miliki: "+p)
				}
			}
			if values.Int("is_default") == 1 && (creating || role.Int("is_default") != 1) {
				for _, p := range picked {
					if !application.Can(c, p) {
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
				application.LogCreate(c, "roles", db.Row{"id": id}.String("id"), values.String("name"), after)
			} else {
				application.LogUpdate(c, "roles", role.String("id"), values.String("name"),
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
	c.View("roles/form", map[string]any{"Title": title, "Role": values, "Creating": creating, "Groups": application.AllGroups(c), "Checked": checked, "Errors": errs})
}

func roleDelete(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	r := application.FindRole(c, "id", c.Arg(0))
	if r == nil {
		c.Abort(404, "Role tidak ditemukan.")
		return
	}
	n, err := c.DB.Where("role", r.String("slug")).CountAllResults("users")
	c.Check(err)
	perms := application.RolePermissions(c, r["id"])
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
		if why == "" && !application.Can(c, p) {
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
	application.LogDelete(c, "roles", r.String("id"), r.String("name"), map[string]any{"slug": r.String("slug"), "permissions": perms})
	c.Session.SetFlashdata("success", "Role dihapus.")
	c.Redirect("admin/roles")
}
