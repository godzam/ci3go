package database

import (
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"sort"
	"strings"
)

var (
	identRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.([A-Za-z_][A-Za-z0-9_]*|\*))?$`)
	funcRe  = regexp.MustCompile(`(?i)^(count|sum|min|max|avg)\((\*|[A-Za-z_][A-Za-z0-9_.]*)\)$`)
	aliasRe = regexp.MustCompile(`(?i)\s+(as\s+)?`)
	onRe    = regexp.MustCompile(`^\s*([A-Za-z0-9_.]+)\s*(=|!=|<>|<=|>=|<|>)\s*([A-Za-z0-9_.]+)\s*$`)
)

type cond struct {
	conj, sql string
	args      []any
}

// Query adalah satu rangkaian Query Builder. Tidak dibagi antar request.
type Query struct {
	db                    *DB
	table                 string
	cols, joins           []string
	groups, orders        []string
	wheres, havings       []cond
	limit, offset         int
	distinct, groupOpened bool
	selArgs, fromArgs     []any
	fromSQL               string
	err                   error
}

func (d *DB) New() *Query                              { return &Query{db: d} }
func (d *DB) From(t string) *Query                     { return d.New().From(t) }
func (d *DB) Select(c ...string) *Query                { return d.New().Select(c...) }
func (d *DB) Where(f string, v any) *Query             { return d.New().Where(f, v) }
func (d *DB) Get(t string) ([]Row, error)              { return d.New().Get(t) }
func (d *DB) Insert(t string, data Row) (int64, error) { return d.New().Insert(t, data) }
func (d *DB) GetWhere(t string, w Row) ([]Row, error) {
	q := d.New()
	for _, k := range keys(w) {
		q.Where(k, w[k])
	}
	return q.Get(t)
}

func keys(r Row) []string {
	k := make([]string, 0, len(r))
	for n := range r {
		k = append(k, n)
	}
	sort.Strings(k)
	return k
}

// ident memvalidasi lalu mengutip nama tabel/kolom. Input liar ditolak.
func (q *Query) ident(s string) string {
	s = strings.TrimSpace(s)
	if s == "*" {
		return s
	}
	if !identRe.MatchString(s) {
		q.err = fmt.Errorf("database: identifier tidak valid: %q", s)
		return "invalid"
	}
	c := `"`
	if q.db.Driver != "postgre" { // SQLite menganggap "kolom_salah" sebagai teks; backtick tidak
		c = "`"
	}
	parts := strings.Split(s, ".")
	for i, p := range parts {
		if p != "*" {
			parts[i] = c + p + c
		}
	}
	return strings.Join(parts, ".")
}

// aliased menangani "users u", "name AS nama", "COUNT(*) AS total".
func (q *Query) aliased(s string) string {
	p := aliasRe.Split(strings.TrimSpace(s), -1)
	var base string
	if m := funcRe.FindStringSubmatch(p[0]); m != nil {
		base = strings.ToUpper(m[1]) + "(" + q.ident(m[2]) + ")"
	} else {
		base = q.ident(p[0])
	}
	switch len(p) {
	case 1:
		return base
	case 2:
		return base + " AS " + q.ident(p[1])
	}
	q.err = fmt.Errorf("database: ekspresi tidak valid: %q", s)
	return base
}

func (q *Query) Select(cols ...string) *Query {
	for _, c := range cols {
		for _, p := range strings.Split(c, ",") {
			q.cols = append(q.cols, q.aliased(p))
		}
	}
	return q
}
func (q *Query) Distinct() *Query     { q.distinct = true; return q }
func (q *Query) From(t string) *Query { q.table, q.fromSQL = t, ""; return q }

func (q *Query) Join(table, on string, kind ...string) *Query {
	k := ""
	if len(kind) > 0 {
		switch u := strings.ToUpper(kind[0]); u {
		case "LEFT", "RIGHT", "INNER", "LEFT OUTER", "RIGHT OUTER":
			k = u + " "
		default:
			q.err = errors.New("database: jenis join tidak valid")
		}
	}
	m := onRe.FindStringSubmatch(on)
	if m == nil {
		q.err = fmt.Errorf("database: kondisi join tidak valid: %q", on)
		return q
	}
	q.joins = append(q.joins, k+"JOIN "+q.aliased(table)+" ON "+q.ident(m[1])+" "+m[2]+" "+q.ident(m[3]))
	return q
}

func (q *Query) compare(field string, v any) (string, []any) {
	p := strings.Fields(field)
	if len(p) == 0 {
		q.err = errors.New("database: kolom kosong")
		return "1=0", nil
	}
	op := "="
	if len(p) > 1 {
		op = strings.ToUpper(strings.Join(p[1:], " "))
	}
	switch op {
	case "=", "!=", "<>", "<", ">", "<=", ">=", "LIKE", "NOT LIKE":
	default:
		q.err = fmt.Errorf("database: operator tidak valid: %q", op)
	}
	col := q.ident(p[0])
	if v == nil {
		if op == "!=" || op == "<>" {
			return col + " IS NOT NULL", nil
		}
		return col + " IS NULL", nil
	}
	return col + " " + op + " ?", []any{v}
}

func (q *Query) add(conj, s string, a []any) *Query {
	if q.groupOpened || len(q.wheres) == 0 {
		if q.groupOpened {
			q.groupOpened = false
		}
		conj = ""
	}
	q.wheres = append(q.wheres, cond{conj, s, a})
	return q
}

func (q *Query) Where(f string, v any) *Query   { s, a := q.compare(f, v); return q.add("AND", s, a) }
func (q *Query) OrWhere(f string, v any) *Query { s, a := q.compare(f, v); return q.add("OR", s, a) }

func (q *Query) in(conj, not, field string, values any) *Query {
	rv := reflect.ValueOf(values)
	if rv.Kind() != reflect.Slice || rv.Len() == 0 {
		if not != "" {
			return q.add(conj, "1=1", nil)
		}
		return q.add(conj, "1=0", nil)
	}
	args := make([]any, rv.Len())
	for i := range args {
		args[i] = rv.Index(i).Interface()
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	return q.add(conj, q.ident(field)+" "+not+"IN ("+marks+")", args)
}
func (q *Query) WhereIn(f string, v any) *Query    { return q.in("AND", "", f, v) }
func (q *Query) OrWhereIn(f string, v any) *Query  { return q.in("OR", "", f, v) }
func (q *Query) WhereNotIn(f string, v any) *Query { return q.in("AND", "NOT ", f, v) }
func (q *Query) OrWhereNotIn(f string, v any) *Query {
	return q.in("OR", "NOT ", f, v)
}

func (q *Query) like(conj, not, field, match string, side ...string) *Query {
	e := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(match)
	before, after := "%", "%"
	if len(side) > 0 {
		switch side[0] {
		case "before":
			after = ""
		case "after":
			before = ""
		case "none":
			before, after = "", ""
		case "both", "":
		default:
			q.err = fmt.Errorf("database: posisi like tidak valid: %q", side[0])
		}
	}
	column := q.ident(field)
	if q.db.Driver == "postgre" { // PostgreSQL tidak bisa LIKE pada angka/tanggal tanpa cast
		column = "CAST(" + column + " AS TEXT)"
	}
	return q.add(conj, "LOWER("+column+") "+not+"LIKE LOWER(?) ESCAPE '!'", []any{before + e + after})
}

// Like: side opsional "both" (bawaan), "before", "after", "none".
func (q *Query) Like(f, m string, side ...string) *Query { return q.like("AND", "", f, m, side...) }
func (q *Query) OrLike(f, m string, side ...string) *Query {
	return q.like("OR", "", f, m, side...)
}
func (q *Query) NotLike(f, m string, side ...string) *Query {
	return q.like("AND", "NOT ", f, m, side...)
}
func (q *Query) OrNotLike(f, m string, side ...string) *Query {
	return q.like("OR", "NOT ", f, m, side...)
}

func (q *Query) group(conj, open string) *Query {
	q.add(conj, open, nil)
	q.groupOpened = true
	return q
}
func (q *Query) GroupStart() *Query      { return q.group("AND", "(") }
func (q *Query) OrGroupStart() *Query    { return q.group("OR", "(") }
func (q *Query) NotGroupStart() *Query   { return q.group("AND", "NOT (") }
func (q *Query) OrNotGroupStart() *Query { return q.group("OR", "NOT (") }
func (q *Query) GroupEnd() *Query {
	q.wheres = append(q.wheres, cond{"", ")", nil})
	q.groupOpened = false
	return q
}

func (q *Query) GroupBy(cols ...string) *Query {
	for _, c := range cols {
		q.groups = append(q.groups, q.ident(c))
	}
	return q
}
func (q *Query) Having(f string, v any) *Query   { return q.having("AND", f, v) }
func (q *Query) OrHaving(f string, v any) *Query { return q.having("OR", f, v) }

func (q *Query) having(conj, f string, v any) *Query {
	p := strings.Fields(f)
	var s string
	var a []any
	if len(p) > 0 && funcRe.MatchString(p[0]) {
		m := funcRe.FindStringSubmatch(p[0])
		op := "="
		if len(p) > 1 {
			op = p[1]
		}
		if !strings.Contains(" = != <> < > <= >= ", " "+op+" ") {
			q.err = errors.New("database: operator having tidak valid")
		}
		s, a = strings.ToUpper(m[1])+"("+q.ident(m[2])+") "+op+" ?", []any{v}
	} else {
		s, a = q.compare(f, v)
	}
	if len(q.havings) == 0 {
		conj = ""
	}
	q.havings = append(q.havings, cond{conj, s, a})
	return q
}

func (q *Query) OrderBy(col string, dir ...string) *Query {
	d := "ASC"
	if len(dir) > 0 && strings.EqualFold(dir[0], "desc") {
		d = "DESC"
	}
	q.orders = append(q.orders, q.ident(col)+" "+d)
	return q
}
func (q *Query) Limit(n int, offset ...int) *Query {
	q.limit = n
	if len(offset) > 0 {
		q.offset = offset[0]
	}
	return q
}

func render(conds []cond) (string, []any) {
	var b strings.Builder
	var args []any
	for _, c := range conds {
		if c.conj != "" {
			b.WriteString(" " + c.conj)
		}
		b.WriteString(" " + c.sql)
		args = append(args, c.args...)
	}
	return b.String(), args
}

// SQL menghasilkan SELECT beserta binding (= get_compiled_select).
func (q *Query) SQL() (string, []any, error) {
	cols := "*"
	if len(q.cols) > 0 {
		cols = strings.Join(q.cols, ", ")
	}
	s := "SELECT "
	if q.distinct {
		s += "DISTINCT "
	}
	args := append([]any{}, q.selArgs...)
	from := q.fromSQL
	if from == "" {
		from = q.aliased(q.table)
	} else {
		args = append(args, q.fromArgs...)
	}
	s += cols + " FROM " + from
	if len(q.joins) > 0 {
		s += " " + strings.Join(q.joins, " ")
	}
	if len(q.wheres) > 0 {
		w, a := render(q.wheres)
		s, args = s+" WHERE"+w, append(args, a...)
	}
	if len(q.groups) > 0 {
		s += " GROUP BY " + strings.Join(q.groups, ", ")
	}
	if len(q.havings) > 0 {
		w, a := render(q.havings)
		s, args = s+" HAVING"+w, append(args, a...)
	}
	if len(q.orders) > 0 {
		s += " ORDER BY " + strings.Join(q.orders, ", ")
	}
	if q.limit > 0 {
		s += fmt.Sprintf(" LIMIT %d", q.limit)
		if q.offset > 0 {
			s += fmt.Sprintf(" OFFSET %d", q.offset)
		}
	}
	return s, args, q.err
}

func (q *Query) Get(table ...string) ([]Row, error) {
	if len(table) > 0 {
		q.table = table[0]
	}
	s, a, err := q.SQL()
	if err != nil {
		return nil, err
	}
	return q.db.Query(s, a...)
}

// Row mengembalikan baris pertama, atau nil bila tidak ada.
func (q *Query) Row(table ...string) (Row, error) {
	rows, err := q.Limit(1).Get(table...)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return rows[0], nil
}

func (q *Query) CountAllResults(table ...string) (int64, error) {
	if len(table) > 0 {
		q.table = table[0]
	}
	c := *q
	c.orders, c.limit, c.offset = nil, 0, 0
	s, a, err := c.SQL()
	if err != nil {
		return 0, err
	}
	rows, err := q.db.Query("SELECT COUNT(*) AS n FROM ("+s+") AS sub", a...)
	if err != nil {
		return 0, err
	}
	return rows[0].Int("n"), nil
}

func (q *Query) insertSQL(table string, data []Row) (string, []any, error) {
	if len(data) == 0 || len(data[0]) == 0 {
		return "", nil, errors.New("database: tidak ada data untuk insert")
	}
	names := keys(data[0])
	cols := make([]string, len(names))
	for i, n := range names {
		cols[i] = q.ident(n)
	}
	one := "(" + strings.TrimSuffix(strings.Repeat("?,", len(names)), ",") + ")"
	var tuples []string
	var args []any
	for _, row := range data {
		if len(row) != len(names) {
			return "", nil, errors.New("database: kolom insert batch tidak seragam")
		}
		for _, n := range names {
			v, ok := row[n]
			if !ok {
				return "", nil, errors.New("database: kolom insert batch tidak seragam")
			}
			args = append(args, v)
		}
		tuples = append(tuples, one)
	}
	s := "INSERT INTO " + q.ident(table) + " (" + strings.Join(cols, ", ") + ") VALUES " + strings.Join(tuples, ", ")
	return s, args, q.err
}

// Insert mengembalikan insert_id (0 bila tabel tidak punya kolom id otomatis di MySQL/SQLite).
// Untuk PostgreSQL gunakan InsertReturning bila perlu id.
func (q *Query) Insert(table string, data Row) (int64, error) {
	s, a, err := q.insertSQL(table, []Row{data})
	if err != nil {
		return 0, err
	}
	res, err := q.db.Exec(s, a...)
	if err != nil || q.db.Driver == "postgre" {
		return 0, err
	}
	return res.LastInsertId()
}

func (q *Query) InsertReturning(table string, data Row, idCol string) (int64, error) {
	if q.db.Driver != "postgre" {
		return q.Insert(table, data)
	}
	s, a, err := q.insertSQL(table, []Row{data})
	if err != nil {
		return 0, err
	}
	ret := q.ident(idCol)
	if q.err != nil {
		return 0, q.err
	}
	var id int64
	err = q.db.ex.QueryRowContext(q.db.ctx, q.db.rebind(s+" RETURNING "+ret), a...).Scan(&id)
	return id, err
}

func (q *Query) InsertBatch(table string, data []Row) error {
	s, a, err := q.insertSQL(table, data)
	if err != nil {
		return err
	}
	_, err = q.db.Exec(s, a...)
	return err
}

func (q *Query) Update(table string, data Row) (int64, error) {
	if len(data) == 0 {
		return 0, errors.New("database: tidak ada data untuk update")
	}
	if len(q.wheres) == 0 {
		return 0, errors.New("database: update tanpa where ditolak")
	}
	var set []string
	var args []any
	for _, n := range keys(data) {
		set = append(set, q.ident(n)+" = ?")
		args = append(args, data[n])
	}
	w, a := render(q.wheres)
	s := "UPDATE " + q.ident(table) + " SET " + strings.Join(set, ", ") + " WHERE" + w
	if q.err != nil {
		return 0, q.err
	}
	res, err := q.db.Exec(s, append(args, a...)...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (q *Query) Delete(table string) (int64, error) {
	if len(q.wheres) == 0 {
		return 0, errors.New("database: delete tanpa where ditolak")
	}
	w, a := render(q.wheres)
	s := "DELETE FROM " + q.ident(table) + " WHERE" + w
	if q.err != nil {
		return 0, q.err
	}
	res, err := q.db.Exec(s, a...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
