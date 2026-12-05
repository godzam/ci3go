package database

import "testing"

func TestSQL(t *testing.T) {
	d := &DB{Driver: "mysql"}
	s, a, err := d.Select("id, name AS nama").From("users u").Join("roles r", "r.slug = u.role", "left").
		Where("u.id >", 1).GroupStart().Like("name", "a%").OrWhere("email", nil).GroupEnd().
		WhereIn("role", []string{"a", "b"}).OrderBy("id", "desc").Limit(10, 20).SQL()
	want := "SELECT `id`, `name` AS `nama` FROM `users` AS `u` LEFT JOIN `roles` AS `r` ON `r`.`slug` = `u`.`role` WHERE `u`.`id` > ? AND ( LOWER(`name`) LIKE LOWER(?) ESCAPE '!' OR `email` IS NULL ) AND `role` IN (?,?) ORDER BY `id` DESC LIMIT 10 OFFSET 20"
	if err != nil || s != want || len(a) != 4 {
		t.Fatalf("%v\n%s\n%v", err, s, a)
	}
	for _, q := range []*Query{d.From("users; DROP TABLE x"), d.From("users").Where("id = 1 OR 1", 1), d.From("users").OrderBy("id;--")} {
		if _, _, err := q.SQL(); err == nil {
			t.Fatal("injeksi lolos")
		}
	}
	if _, err := d.New().Delete("users"); err == nil {
		t.Fatal("delete tanpa where lolos")
	}
	if got := (&DB{Driver: "postgre"}).rebind("a=? AND b='?' AND c=?"); got != "a=$1 AND b='?' AND c=$2" {
		t.Fatal(got)
	}
}
