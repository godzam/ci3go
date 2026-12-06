package database

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Clone menyalin query agar bisa dipakai ulang.
func (q *Query) Clone() *Query {
	c := *q
	c.cols, c.joins, c.groups, c.orders = slices.Clone(q.cols), slices.Clone(q.joins), slices.Clone(q.groups), slices.Clone(q.orders)
	c.wheres, c.havings, c.selArgs = slices.Clone(q.wheres), slices.Clone(q.havings), slices.Clone(q.selArgs)
	return &c
}

// select_max / select_min / select_avg / select_sum. Alias bawaan = nama kolom.
func (q *Query) aggregate(fn, col string, alias []string) *Query {
	name := col[strings.LastIndex(col, ".")+1:]
	if len(alias) > 0 {
		name = alias[0]
	}
	q.cols = append(q.cols, fn+"("+q.ident(col)+") AS "+q.ident(name))
	return q
}
func (q *Query) SelectMax(col string, alias ...string) *Query { return q.aggregate("MAX", col, alias) }
func (q *Query) SelectMin(col string, alias ...string) *Query { return q.aggregate("MIN", col, alias) }
func (q *Query) SelectAvg(col string, alias ...string) *Query { return q.aggregate("AVG", col, alias) }
func (q *Query) SelectSum(col string, alias ...string) *Query { return q.aggregate("SUM", col, alias) }

// subquery

func (q *Query) sub(s *Query) (string, []any) {
	text, args, err := s.SQL()
	if err != nil {
		q.err = err
	}
	return "(" + text + ")", args
}

func (q *Query) SelectSub(s *Query, alias string) *Query {
	text, args := q.sub(s)
	q.cols = append(q.cols, text+" AS "+q.ident(alias))
	q.selArgs = append(q.selArgs, args...)
	return q
}

func (q *Query) FromSub(s *Query, alias string) *Query {
	text, args := q.sub(s)
	q.fromSQL, q.fromArgs = text+" AS "+q.ident(alias), args
	return q
}

// WhereSub membandingkan kolom dengan subquery, mis. WhereSub("total >", sub).
func (q *Query) WhereSub(field string, s *Query) *Query {
	p := strings.Fields(field)
	if len(p) == 0 {
		q.err = errors.New("database: kolom kosong")
		return q
	}
	op := "="
	if len(p) > 1 {
		op = strings.ToUpper(strings.Join(p[1:], " "))
	}
	if !slices.Contains([]string{"=", "!=", "<>", "<", ">", "<=", ">="}, op) {
		q.err = fmt.Errorf("database: operator tidak valid: %q", op)
	}
	column := q.ident(p[0])
	text, args := q.sub(s)
	return q.add("AND", column+" "+op+" "+text, args)
}

func (q *Query) inSub(conj, not, field string, s *Query) *Query {
	column := q.ident(field)
	text, args := q.sub(s)
	return q.add(conj, column+" "+not+"IN "+text, args)
}
func (q *Query) WhereInSub(f string, s *Query) *Query    { return q.inSub("AND", "", f, s) }
func (q *Query) WhereNotInSub(f string, s *Query) *Query { return q.inSub("AND", "NOT ", f, s) }
func (q *Query) OrWhereInSub(f string, s *Query) *Query  { return q.inSub("OR", "", f, s) }

// Increment menambah nilai kolom angka secara atomik (= set('x','x+1',FALSE)).
func (q *Query) Increment(table, column string, n int64) (int64, error) {
	if len(q.wheres) == 0 {
		return 0, errors.New("database: update tanpa where ditolak")
	}
	col := q.ident(column)
	w, a := render(q.wheres)
	s := "UPDATE " + q.ident(table) + " SET " + col + " = " + col + " + ? WHERE" + w
	if q.err != nil {
		return 0, q.err
	}
	res, err := q.db.Exec(s, append([]any{n}, a...)...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// UpdateBatch = update_batch($table, $data, $index), dalam satu transaksi.
func (q *Query) UpdateBatch(table string, data []Row, index string) (total int64, err error) {
	if len(data) == 0 {
		return 0, errors.New("database: tidak ada data untuk update")
	}
	run := func(tx *DB) error {
		total = 0
		for _, row := range data {
			key, ok := row[index]
			if !ok || key == nil {
				return fmt.Errorf("database: baris update batch tanpa %q", index)
			}
			set := Row{}
			for k, v := range row {
				if k != index {
					set[k] = v
				}
			}
			c := q.Clone()
			c.db = tx
			if len(c.wheres) > 0 { // syarat awal dikurung agar OR tidak melebar
				w, a := render(c.wheres)
				c.wheres = []cond{{"", "(" + w + " )", a}}
			}
			n, err := c.Where(index, key).Update(table, set)
			if err != nil {
				return err
			}
			total += n
		}
		return nil
	}
	if q.db.inTransaction() {
		return total, run(q.db)
	}
	return total, q.db.Transaction(run)
}

// Replace = replace(): sisipkan atau timpa baris menurut kunci unik key.
// MySQL/SQLite memakai REPLACE INTO, PostgreSQL ON CONFLICT (key) DO UPDATE.
func (q *Query) Replace(table string, data Row, key string) error {
	s, a, err := q.insertSQL(table, []Row{data})
	if err != nil {
		return err
	}
	if q.db.Driver == "postgre" {
		var set []string
		for _, n := range keys(data) {
			if n != key {
				set = append(set, q.ident(n)+" = EXCLUDED."+q.ident(n))
			}
		}
		conflict := q.ident(key)
		if len(set) == 0 {
			s += " ON CONFLICT (" + conflict + ") DO NOTHING"
		} else {
			s += " ON CONFLICT (" + conflict + ") DO UPDATE SET " + strings.Join(set, ", ")
		}
	} else {
		s = "REPLACE" + strings.TrimPrefix(s, "INSERT")
	}
	if q.err != nil {
		return q.err
	}
	_, err = q.db.Exec(s, a...)
	return err
}

// Truncate = truncate(): mengosongkan tabel.
func (d *DB) Truncate(table string) error {
	q := d.New()
	name := q.ident(table)
	if q.err != nil {
		return q.err
	}
	s := "TRUNCATE TABLE " + name
	if d.Driver == "sqlite3" {
		s = "DELETE FROM " + name
	}
	_, err := d.Exec(s)
	return err
}

// EmptyTable = empty_table(): DELETE tanpa where, secara sengaja.
func (d *DB) EmptyTable(table string) error {
	q := d.New()
	name := q.ident(table)
	if q.err != nil {
		return q.err
	}
	_, err := d.Exec("DELETE FROM " + name)
	return err
}

// CountAll = count_all($table).
func (d *DB) CountAll(table string) (int64, error) { return d.New().CountAllResults(table) }
