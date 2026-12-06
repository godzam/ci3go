package settings

import (
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"strings"
)

func saveSettings(c *core.Context, values map[string]string) {
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		for name, value := range values {
			n, err := tx.Where("name", name).CountAllResults("settings")
			if err != nil {
				return err
			}
			row := db.Row{"value": value, "updated_at": helpers.Now()}
			if n > 0 {
				_, err = tx.Where("name", name).Update("settings", row)
			} else {
				row["name"] = name
				_, err = tx.Insert("settings", row)
			}
			if err != nil {
				return err
			}
		}
		return nil
	}))
	delete(c.Cache, "settings")
}

func settingsPage(c *core.Context) {
	old := application.LoadSettings(c)
	values := map[string]string{}
	for k, v := range old {
		values[k] = v
	}
	var errs []string
	if c.IsPost() {
		save := map[string]string{}
		for _, g := range application.SettingGroups {
			for _, s := range g.Fields {
				v := strings.TrimSpace(c.Post(s.Name))
				if _, sent := c.R.PostForm[s.Name]; !sent && s.Type != "switch" {
					continue // field yang tidak dikirim tidak diubah
				}
				switch s.Type {
				case "switch":
					if v != "" {
						v = "1"
					} else {
						v = "0"
					}
				case "textarea":
					v = strings.ReplaceAll(v, "\r\n", "\n")
				case "password":
					if v == "" {
						continue
					}
				}
				if p := s.Problem(v); p != "" {
					errs = append(errs, p)
				}
				values[s.Name], save[s.Name] = v, v
			}
		}
		for _, g := range application.SettingGroups {
			for _, s := range g.Fields {
				if s.Type == "switch" && values[s.Name] == "1" {
					for _, r := range s.Requires {
						if values[r] == "" {
							errs = append(errs, s.Label+": lengkapi dulu "+r+".")
						}
					}
				}
			}
		}
		if len(errs) == 0 {
			saveSettings(c, save)
			application.LogUpdate(c, "settings", "", "pengaturan", toAny(old, save), toAny(save, save))
			c.Session.SetFlashdata("success", "Pengaturan disimpan.")
			c.Redirect("admin/settings")
			return
		}
		c.Status(422)
	}
	// nilai rahasia tidak pernah dikirim ke browser
	shown, isSet := map[string]string{}, map[string]bool{}
	for _, g := range application.SettingGroups {
		for _, s := range g.Fields {
			if s.Type == "password" {
				isSet[s.Name] = values[s.Name] != ""
			} else {
				shown[s.Name] = values[s.Name]
			}
		}
	}
	c.View("settings/index", map[string]any{"Title": "Pengaturan", "Groups": application.SettingGroups, "Values": shown, "IsSet": isSet, "Errors": errs})
}

func settingsReset(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	for _, g := range application.SettingGroups {
		if g.Key != c.Post("group") {
			continue
		}
		var names []string
		for _, s := range g.Fields {
			names = append(names, s.Name)
		}
		_, err := c.DB.New().WhereIn("name", names).Delete("settings")
		c.Check(err)
		application.LogEvent(c, "reset", "settings", "", g.Label, nil)
		c.Session.SetFlashdata("success", g.Label+" dikembalikan ke bawaan.")
		c.Redirect("admin/settings")
		return
	}
	c.Abort(404, "Grup tidak ditemukan.")
}

func toAny(m, keys map[string]string) map[string]any {
	out := map[string]any{}
	for k := range keys {
		out[k] = m[k]
	}
	return out
}
