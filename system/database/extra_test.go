package database

import (
	"bytes"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/godzam/ci3go/system/cache"
)

func openTest(t *testing.T) *DB {
	driver, dsn := os.Getenv("TEST_DB_DRIVER"), os.Getenv("TEST_DB_DSN")
	if driver == "" {
		driver, dsn = "sqlite3", t.TempDir()+"/t.db"
	}
	d, err := Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func names(rows []Row, col string) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.String(col))
	}
	return strings.Join(out, ",")
}

func TestBuilderExtras(t *testing.T) {
	d := openTest(t)
	for _, n := range []string{"x_item", "x_item2", "x_item3"} {
		check(t, d.DropTable(n))
	}
	check(t, d.CreateTable("x_item", []Field{{Name: "id", Type: "INT"}, {Name: "name", Type: "VARCHAR", Constraint: "100"}, {Name: "qty", Type: "INT"}}, "id"))
	check(t, d.New().InsertBatch("x_item", []Row{{"id": 1, "name": "apel", "qty": 5}, {"id": 2, "name": "anggur", "qty": 10}, {"id": 3, "name": "=jeruk's \\ x", "qty": 20}}))

	get := func(q *Query) string {
		t.Helper()
		rows, err := q.OrderBy("id").Get("x_item")
		check(t, err)
		return names(rows, "id")
	}
	for got, want := range map[string]string{
		get(d.New().NotLike("name", "ang")):                                                     "1,3",
		get(d.New().Like("name", "a", "after")):                                                 "1,2",
		get(d.Where("id", 3).OrGroupStart().Where("qty <", 6).Where("name", "apel").GroupEnd()): "1,3",
		get(d.New().NotGroupStart().Where("id", 1).OrWhere("id", 2).GroupEnd()):                 "3",
		get(d.Where("id", 1).OrWhereNotIn("id", []int{1, 2})):                                   "1,3",
		get(d.New().WhereInSub("id", d.Select("id").From("x_item").Where("qty >", 7))):          "2,3",
		get(d.New().WhereSub("qty", d.New().SelectMax("qty").From("x_item").Where("id <", 3))):  "2",
	} {
		if got != want {
			t.Errorf("hasil %q, harapan %q", got, want)
		}
	}
	// argumen select-sub, from-sub, dan where harus berurutan
	rows, err := d.Select("s.name").SelectSub(d.New().SelectSum("qty").From("x_item").Where("qty >", 7), "total").
		FromSub(d.Select("id, name").From("x_item").Where("id >", 1), "s").Where("s.id", 2).Get()
	check(t, err)
	if len(rows) != 1 || rows[0].String("name") != "anggur" || rows[0].Int("total") != 30 {
		t.Fatalf("subquery: %v", rows)
	}
	rows, err = d.Select("name, COUNT(*) AS n").GroupBy("name").Having("COUNT(*) >", 5).OrHaving("name", "apel").Get("x_item")
	check(t, err)
	if names(rows, "name") != "apel" {
		t.Fatalf("or having: %v", rows)
	}

	n, err := d.New().UpdateBatch("x_item", []Row{{"id": 1, "qty": 6}, {"id": 2, "qty": 11}}, "id")
	check(t, err)
	if n != 2 {
		t.Fatalf("update batch %d", n)
	}
	// syarat OR sebelumnya tidak boleh membuat update melebar
	_, err = d.Where("id", 1).OrWhere("id", 2).UpdateBatch("x_item", []Row{{"id": 3, "qty": 99}}, "id")
	check(t, err)
	_, err = d.Where("id", 1).Increment("x_item", "qty", 4)
	check(t, err)
	if _, err := d.New().Increment("x_item", "qty", 1); err == nil {
		t.Fatal("increment tanpa where lolos")
	}
	check(t, d.New().Replace("x_item", Row{"id": 2, "name": "melon", "qty": 1}, "id"))
	check(t, d.New().Replace("x_item", Row{"id": 4, "name": "pir", "qty": 2}, "id"))
	rows, err = d.New().OrderBy("id").Get("x_item")
	check(t, err)
	if names(rows, "qty") != "10,1,20,2" {
		t.Fatalf("qty: %v", rows)
	}

	// cache query
	store := cache.NewMemory()
	c := d.Cached(store, time.Minute)
	read := func() Row {
		t.Helper()
		r, err := c.Where("id", 1).Row("x_item")
		check(t, err)
		return r
	}
	first := read()
	_, err = d.Where("id", 1).Update("x_item", Row{"name": "baru", "qty": 1000000})
	check(t, err)
	if again := read(); again.String("name") != first.String("name") || again.Int("qty") != 10 {
		t.Fatalf("cache tidak dipakai: %v", again)
	}
	check(t, CacheDeleteAll(store))
	if r := read(); r.String("name") != "baru" || r.Int("qty") != 1000000 {
		t.Fatalf("cache tidak dibersihkan: %v", r)
	}
	if r := read(); r.Int("qty") != 1000000 {
		t.Fatalf("tipe angka berubah di cache: %v", r)
	}
	check(t, d.CreateTable("x_item3", []Field{{Name: "id", Type: "INT"}, {Name: "note", Type: "TEXT", Null: true}, {Name: "at", Type: "DATETIME", Null: true}}, "id"))
	_, err = d.Insert("x_item3", Row{"id": 1, "note": nil, "at": "2026-01-02 03:04:05"})
	check(t, err)
	for range 2 {
		r, err := c.Where("id", 1).Row("x_item3")
		check(t, err)
		if _, ok := r["note"]; !ok || r["note"] != nil || !strings.HasPrefix(r.String("at"), "2026-01-02") {
			t.Fatalf("null/tanggal di cache: %#v", r)
		}
	}

	// utilitas
	tables, err := d.ListTables()
	check(t, err)
	fields, err := d.ListFields("x_item")
	check(t, err)
	if !slices.Contains(tables, "x_item") || strings.Join(fields, ",") != "id,name,qty" {
		t.Fatalf("%v %v", tables, fields)
	}
	check(t, d.OptimizeTable("x_item"))
	var b bytes.Buffer
	check(t, d.CSVFromQuery(&b, ';', "SELECT id, name FROM x_item WHERE id >= ? ORDER BY id", 3))
	if want := "id;name\r\n3;'=jeruk's \\ x\r\n4;pir\r\n"; b.String() != want {
		t.Fatalf("csv %q", b.String())
	}
	b.Reset()
	check(t, d.XMLFromQuery(&b, "", "", "SELECT id, name FROM x_item WHERE id = ?", 3))
	if !strings.Contains(b.String(), "<name>=jeruk&#39;s \\ x</name>") {
		t.Fatal(b.String())
	}
	if d.Driver != "postgre" {
		b.Reset()
		check(t, d.Backup(&b, "x_item"))
		dump := b.String()
		check(t, d.DropTable("x_item"))
		for _, s := range strings.Split(dump, ";\n") {
			if strings.TrimSpace(s) != "" {
				_, err := d.Exec(s)
				check(t, err)
			}
		}
		r, err := d.Where("id", 3).Row("x_item")
		check(t, err)
		if r.String("name") != "=jeruk's \\ x" {
			t.Fatalf("pulihkan backup: %q", r.String("name"))
		}
	}

	// forge
	check(t, d.RenameColumn("x_item", "name", "title"))
	check(t, d.RenameTable("x_item", "x_item2"))
	if d.Driver != "sqlite3" {
		check(t, d.ModifyColumn("x_item2", Field{Name: "title", Type: "VARCHAR", Constraint: "200", Null: true}))
	}
	check(t, d.DropColumn("x_item2", "qty"))
	fields, err = d.ListFields("x_item2")
	check(t, err)
	if strings.Join(fields, ",") != "id,title" {
		t.Fatal(fields)
	}
	check(t, d.Truncate("x_item2"))
	count, err := d.CountAll("x_item2")
	check(t, err)
	if count != 0 {
		t.Fatal(count)
	}
	for _, n := range []string{"x_item2", "x_item3"} {
		check(t, d.DropTable(n))
	}
}
