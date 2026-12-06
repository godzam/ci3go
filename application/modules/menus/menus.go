package menus

import (
	"encoding/json"
	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"github.com/godzam/ci3go/system/helpers"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const maxMenuDepth = 2

type menuRow struct {
	ID, Parent, Depth            int
	Type, Label, Icon, URL, Perm string
	Super, Active                bool
}

func menuRows(c *core.Context) []menuRow {
	rows, err := c.DB.New().OrderBy("position").OrderBy("id").Get("menus")
	if err != nil {
		return nil // tabel hilang tidak boleh merusak sidebar
	}
	var out []menuRow
	for _, r := range rows {
		out = append(out, menuRow{ID: int(r.Int("id")), Parent: int(r.Int("parent_id")), Type: r.String("type"), Label: r.String("label"),
			Icon: r.String("icon"), URL: r.String("url"), Perm: r.String("permission"), Super: r.Int("super_admin") == 1, Active: r.Int("is_active") == 1})
	}
	return out
}

// menuTree mengurutkan baris menurut pohon dan mengisi Depth.
func menuTree(rows []menuRow) []menuRow {
	var out []menuRow
	var walk func(parent, depth int)
	walk = func(parent, depth int) {
		if depth > 10 {
			return
		}
		for _, r := range rows {
			if r.Parent == parent && r.ID != parent {
				r.Depth = depth
				out = append(out, r)
				walk(r.ID, depth+1)
			}
		}
	}
	walk(0, 0)
	return out
}

func builtMenu(c *core.Context) []application.MenuItem {
	rows := menuRows(c)
	var build func(parent, depth int) []application.MenuItem
	build = func(parent, depth int) []application.MenuItem {
		var out []application.MenuItem
		for _, r := range rows {
			if r.Parent != parent || !r.Active || depth > maxMenuDepth {
				continue
			}
			if r.Type == "section" {
				out = append(out, application.MenuItem{Section: r.Label})
				continue
			}
			m := application.MenuItem{Label: r.Label, Icon: r.Icon, Permission: r.Perm, Super: r.Super, Children: build(r.ID, depth+1)}
			if r.Type == "dropdown" {
				if len(m.Children) == 0 {
					continue
				}
			} else {
				if strings.TrimSpace(r.URL) == "" {
					continue
				}
				if _, ok := application.SafeLink(r.URL); ok {
					m.URL = strings.TrimLeft(strings.TrimSpace(r.URL), "/")
				} else {
					m.URL = "#"
				}
			}
			out = append(out, m)
		}
		return out
	}
	return build(0, 0)
}

// parentsFromOrder = App\Menus\MenuTree::parents: urutan [[id, kedalaman]] seluruh menu.
func parentsFromOrder(order [][2]int, known map[int]bool) ([]int, map[int]int) {
	parents := map[int]int{}
	var ids []int
	var stack [maxMenuDepth + 1]int
	for _, p := range order {
		id, depth := p[0], p[1]
		if _, seen := parents[id]; seen || !known[id] || depth < 0 || depth > maxMenuDepth {
			return nil, nil
		}
		parent := 0
		for d := depth - 1; d >= 0; d-- {
			if stack[d] != 0 {
				parent = stack[d]
				break
			}
		}
		parents[id], ids, stack[depth] = parent, append(ids, id), id
		for d := depth + 1; d <= maxMenuDepth; d++ {
			stack[d] = 0
		}
	}
	if len(parents) == 0 || len(parents) != len(known) {
		return nil, nil
	}
	return ids, parents
}

// canNest: induk baru harus ada, bukan anak sendiri, dan kedalaman tetap dalam batas.
func canNest(rows []menuRow, id, parent int) bool {
	if parent == 0 {
		return true
	}
	byID := map[int]menuRow{}
	for _, r := range rows {
		byID[r.ID] = r
	}
	p, ok := byID[parent]
	if !ok || parent == id || p.Type == "section" {
		return false
	}
	depth := 0
	for x := p.Parent; x > 0; x = byID[x].Parent {
		if x == id || depth > 10 {
			return false
		}
		depth++
	}
	height := 0
	var measure func(int, int)
	measure = func(x, h int) {
		height = max(height, h)
		for _, r := range rows {
			if r.Parent == x && h < 10 {
				measure(r.ID, h+1)
			}
		}
	}
	if id > 0 {
		measure(id, 0)
	}
	return depth+1+height <= maxMenuDepth
}

func saveOrder(c *core.Context, ids []int, parents map[int]int) {
	c.Check(c.DB.Transaction(func(tx *db.DB) error {
		for i, id := range ids {
			if _, err := tx.Where("id", id).Update("menus", db.Row{"parent_id": parents[id], "position": i + 1, "updated_at": helpers.Now()}); err != nil {
				return err
			}
		}
		return nil
	}))
}

func menuIndex(c *core.Context) {
	c.View("menus/index", map[string]any{"Title": "Menu builder", "Rows": menuTree(menuRows(c)), "CanCreate": application.Can(c, "menus.create"),
		"CanEdit": application.Can(c, "menus.edit"), "CanDelete": application.Can(c, "menus.delete")})
}

// menuReorder menerima "order" (JSON [[id,kedalaman]], sama dengan PHP) atau tombol naik/turun.
func menuReorder(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	tree := menuTree(menuRows(c))
	known := map[int]bool{}
	for _, r := range tree {
		known[r.ID] = true
	}
	var order [][2]int
	if raw := c.Post("order"); raw != "" {
		if json.Unmarshal([]byte(raw), &order) != nil {
			c.Abort(422, "Urutan tidak valid.")
			return
		}
	} else {
		id, _ := strconv.Atoi(c.Post("id"))
		at := slices.IndexFunc(tree, func(r menuRow) bool { return r.ID == id })
		if at < 0 {
			c.Abort(404, "Menu tidak ditemukan.")
			return
		}
		// blok = item beserta seluruh anaknya
		end := func(i int) int {
			j := i + 1
			for j < len(tree) && tree[j].Depth > tree[i].Depth {
				j++
			}
			return j
		}
		a, b := -1, -1
		if c.Post("move") == "up" {
			for i := at - 1; i >= 0 && tree[i].Depth >= tree[at].Depth; i-- {
				if tree[i].Depth == tree[at].Depth {
					a, b = i, at
					break
				}
			}
		} else if n := end(at); n < len(tree) && tree[n].Depth == tree[at].Depth {
			a, b = at, n
		}
		if a >= 0 {
			tree = slices.Concat(tree[:a], tree[b:end(b)], tree[a:b], tree[end(b):])
		}
		for _, r := range tree {
			order = append(order, [2]int{r.ID, min(r.Depth, maxMenuDepth)})
		}
	}
	ids, parents := parentsFromOrder(order, known)
	if ids == nil {
		c.Abort(422, "Urutan tidak lengkap atau tidak valid.")
		return
	}
	saveOrder(c, ids, parents)
	application.LogEvent(c, "reorder", "menus", "", "Menu sidebar", nil)
	c.Redirect("admin/menus")
}

var iconRe = regexp.MustCompile(`(?i)[^a-z0-9 \-]`)

func menuForm(c *core.Context) {
	rows := menuRows(c)
	item := menuRow{Type: "link", Active: true}
	creating := c.Arg(0) == ""
	if !creating {
		i := slices.IndexFunc(rows, func(r menuRow) bool { return strconv.Itoa(r.ID) == c.Arg(0) })
		if i < 0 {
			c.Abort(404, "Menu tidak ditemukan.")
			return
		}
		item = rows[i]
	}
	before := item
	var errs []string
	if c.IsPost() {
		item.Type = c.Post("type")
		if item.Type != "section" && item.Type != "dropdown" {
			item.Type = "link"
		}
		item.Label = strings.TrimSpace(c.Post("label"))
		item.Icon = iconRe.ReplaceAllString(strings.TrimSpace(c.Post("icon")), "")
		item.URL = strings.TrimSpace(c.Post("url"))
		item.Perm = strings.TrimSpace(c.Post("permission"))
		item.Super, item.Active = c.Post("super_admin") != "", c.Post("is_active") != ""
		item.Parent, _ = strconv.Atoi(c.Post("parent_id"))
		if item.Label == "" || utf8.RuneCountInString(item.Label) > 120 || len(item.Icon) > 60 {
			errs = append(errs, "Label wajib diisi (maks. 120) dan ikon maks. 60 karakter.")
		}
		if item.Type == "link" {
			if _, ok := application.SafeLink(item.URL); !ok || len(item.URL) > 255 {
				errs = append(errs, "Alamat tidak valid. Pakai halaman situs ini (mis. page/tentang) atau http(s)://.")
			}
		} else {
			item.URL = ""
		}
		if item.Type == "section" {
			item.Icon = ""
			if item.Parent != 0 {
				errs = append(errs, "Judul bagian harus di tingkat teratas.")
			}
			if slices.ContainsFunc(rows, func(r menuRow) bool { return item.ID > 0 && r.Parent == item.ID }) {
				errs = append(errs, "Item yang punya anak tidak bisa menjadi judul bagian.")
			}
		}
		if item.Perm != "" && !slices.Contains(application.AllPermissions(c), item.Perm) && item.Perm != before.Perm {
			errs = append(errs, "Izin tidak dikenal.")
		}
		if item.Parent != before.Parent || creating {
			if !canNest(rows, item.ID, item.Parent) {
				errs = append(errs, "Induk tidak valid atau menu terlalu dalam.")
			}
		}
		if len(errs) == 0 {
			boolean := func(b bool) int {
				if b {
					return 1
				}
				return 0
			}
			row := db.Row{"type": item.Type, "label": item.Label, "icon": item.Icon, "url": item.URL, "permission": item.Perm,
				"super_admin": boolean(item.Super), "is_active": boolean(item.Active), "parent_id": item.Parent, "updated_at": helpers.Now()}
			values := func(m menuRow) map[string]any {
				return map[string]any{"type": m.Type, "label": m.Label, "icon": m.Icon, "url": m.URL, "permission": m.Perm,
					"super_admin": boolean(m.Super), "is_active": boolean(m.Active), "parent_id": m.Parent}
			}
			if creating {
				last, err := c.DB.Select("MAX(position) AS p").From("menus").Get()
				c.Check(err)
				row["position"], row["created_at"] = int(last[0].Int("p"))+1, helpers.Now()
				n, err := c.DB.New().InsertReturning("menus", row, "id")
				c.Check(err)
				application.LogCreate(c, "menus", strconv.FormatInt(n, 10), item.Label, values(item))
			} else {
				_, err := c.DB.Where("id", item.ID).Update("menus", row)
				c.Check(err)
				application.LogUpdate(c, "menus", c.Arg(0), item.Label, values(before), values(item))
			}
			c.Session.SetFlashdata("success", "Menu disimpan.")
			c.Redirect("admin/menus")
			return
		}
		c.Status(422)
	}
	var parents []menuRow
	for _, r := range menuTree(rows) {
		if r.Type != "section" && (item.ID == 0 || r.ID != item.ID) && r.Depth < maxMenuDepth {
			parents = append(parents, r)
		}
	}
	title := "Tambah menu"
	if !creating {
		title = "Ubah menu"
	}
	c.View("menus/form", map[string]any{"Title": title, "Item": item, "Parents": parents, "Groups": application.AllGroups(c), "Errors": errs})
}

func menuDelete(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	r, err := c.DB.Where("id", c.Arg(0)).Row("menus")
	c.Check(err)
	if r == nil {
		c.Abort(404, "Menu tidak ditemukan.")
		return
	}
	c.Check(c.DB.Transaction(func(tx *db.DB) error { // anak naik ke induk item yang dihapus
		if _, err := tx.Where("parent_id", r["id"]).Update("menus", db.Row{"parent_id": r.Int("parent_id")}); err != nil {
			return err
		}
		_, err := tx.Where("id", r["id"]).Delete("menus")
		return err
	}))
	application.LogDelete(c, "menus", r.String("id"), r.String("label"), map[string]any{"label": r.String("label"), "url": r.String("url")})
	c.Redirect("admin/menus")
}
