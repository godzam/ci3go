package application

import (
	"github.com/godzam/ci3go/system/core"
	db "github.com/godzam/ci3go/system/database"
	"net/url"
	"slices"
	"strconv"
)

const perPage = 20

type PageLink struct {
	N      int
	URL    string
	Active bool
}

// List = tabel server-side (pengganti DataTables): cari, urut, halaman di SQL.
type List struct {
	Rows         []db.Row
	Search, Sort string
	Dir, Base    string
	Total        int64
	Pages        []PageLink
	SortURL      map[string]string
	Export       url.Values
}

func NewList(c *core.Context, q *db.Query, path string, search, sortable []string, defSort, defDir string) List {
	l := List{Search: c.Get("q"), Sort: c.Get("sort"), Dir: c.Get("dir"), Base: c.SiteURL(path), SortURL: map[string]string{}}
	if !slices.Contains(sortable, l.Sort) {
		l.Sort, l.Dir = defSort, defDir
	}
	if l.Dir != "asc" {
		l.Dir = "desc"
	}
	if l.Search != "" && len(search) > 0 {
		q.GroupStart()
		for i, f := range search {
			if i == 0 {
				q.Like(f, l.Search)
			} else {
				q.OrLike(f, l.Search)
			}
		}
		q.GroupEnd()
	}
	var err error
	l.Total, err = q.CountAllResults()
	c.Check(err)
	page, _ := strconv.Atoi(c.Get("page"))
	last := max(int((l.Total+perPage-1)/perPage), 1)
	page = min(max(page, 1), last)
	l.Rows, err = q.OrderBy(l.Sort, l.Dir).Limit(perPage, (page-1)*perPage).Get()
	c.Check(err)
	query := func(extra map[string]string) string {
		v := c.R.URL.Query()
		for k, x := range extra {
			v.Set(k, x)
		}
		return l.Base + "?" + v.Encode()
	}
	for _, s := range sortable {
		dir := "asc"
		if s == l.Sort && l.Dir == "asc" {
			dir = "desc"
		}
		l.SortURL[s] = query(map[string]string{"sort": s, "dir": dir, "page": "1"})
	}
	if last > 1 {
		numbers := []int{1}
		for p := max(2, page-2); p <= min(last-1, page+2); p++ {
			numbers = append(numbers, p)
		}
		for _, p := range append(numbers, last) {
			l.Pages = append(l.Pages, PageLink{p, query(map[string]string{"page": strconv.Itoa(p)}), p == page})
		}
	}
	return l
}

func MustPost(c *core.Context) bool {
	if !c.IsPost() {
		c.Abort(405, "Gunakan POST.")
		return false
	}
	return true
}

func sortStrings(s []string) { slices.Sort(s) }
