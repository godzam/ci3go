// Package database adalah padanan CI3 database: Query Builder, Forge, Migration.
package database

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"
)

type executor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type DB struct {
	Driver string // mysql | postgre | sqlite3
	sql    *sql.DB
	ex     executor
	ctx    context.Context
	logger func(string, time.Duration)
	cache  *queryCache
	tx     bool
}

func (d *DB) inTransaction() bool { return d.tx }

// WithLogger mencatat setiap query (untuk toolbar development).
func (d *DB) WithLogger(f func(string, time.Duration)) *DB { c := *d; c.logger = f; return &c }

func (d *DB) trace(q string, start time.Time) {
	if d.logger != nil {
		d.logger(q, time.Since(start))
	}
}

// Open menerima nama driver gaya CI3: mysqli, mysql, postgre, sqlite3.
func Open(driver, dsn string) (*DB, error) {
	var name string
	switch driver {
	case "mysql", "mysqli":
		driver, name = "mysql", "mysql"
	case "postgre", "postgres", "pgsql":
		driver, name = "postgre", "pgx"
	case "sqlite", "sqlite3":
		driver, name = "sqlite3", "sqlite"
	default:
		return nil, fmt.Errorf("database: driver %q belum didukung", driver)
	}
	s, err := sql.Open(name, dsn)
	if err != nil {
		return nil, err
	}
	if driver == "sqlite3" {
		s.SetMaxOpenConns(1)
	} else {
		s.SetMaxOpenConns(25)
		s.SetConnMaxLifetime(5 * time.Minute)
	}
	if err := s.Ping(); err != nil {
		s.Close()
		return nil, err
	}
	return &DB{Driver: driver, sql: s, ex: s, ctx: context.Background()}, nil
}

func (d *DB) Close() error { return d.sql.Close() }

// WithContext mengikat query pada context request.
func (d *DB) WithContext(ctx context.Context) *DB { c := *d; c.ctx = ctx; return &c }

// Transaction: commit bila fn sukses, rollback bila error atau panic.
func (d *DB) Transaction(fn func(tx *DB) error) error {
	tx, err := d.sql.BeginTx(d.ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	c := *d
	c.ex, c.tx = tx, true
	if err := fn(&c); err != nil {
		return err
	}
	return tx.Commit()
}

// rebind mengubah placeholder ? menjadi $n untuk PostgreSQL (melewati string literal).
func (d *DB) rebind(q string) string {
	if d.Driver != "postgre" {
		return q
	}
	var b strings.Builder
	n, quoted := 0, false
	for _, r := range q {
		if r == '\'' {
			quoted = !quoted
		}
		if r == '?' && !quoted {
			n++
			b.WriteString("$" + strconv.Itoa(n))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// Exec = $this->db->query() untuk perintah tanpa hasil.
func (d *DB) Exec(q string, args ...any) (sql.Result, error) {
	defer d.trace(q, time.Now())
	return d.ex.ExecContext(d.ctx, d.rebind(q), args...)
}

type Row map[string]any

func (r Row) String(k string) string {
	switch v := r[k].(type) {
	case nil:
		return ""
	case time.Time:
		return v.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(v)
	}
}

func (r Row) Int(k string) int64 {
	n, _ := strconv.ParseInt(r.String(k), 10, 64)
	return n
}

// Float membaca kolom desimal; kosong atau tidak valid menjadi 0.
func (r Row) Float(k string) float64 {
	n, _ := strconv.ParseFloat(r.String(k), 64)
	return n
}

// IntPtr = Int, tetapi NULL menjadi nil.
func (r Row) IntPtr(k string) *int64 {
	if r[k] == nil {
		return nil
	}
	n := r.Int(k)
	return &n
}

// FloatPtr = Float, tetapi NULL menjadi nil.
func (r Row) FloatPtr(k string) *float64 {
	if r[k] == nil {
		return nil
	}
	n := r.Float(k)
	return &n
}

// Query = $this->db->query($sql, $binds)->result().
func (d *DB) Query(q string, args ...any) ([]Row, error) {
	key := d.cacheKey(q, args)
	if key != "" {
		if rows, ok := d.cacheLoad(key); ok {
			return rows, nil
		}
	}
	defer d.trace(q, time.Now())
	rows, err := d.ex.QueryContext(d.ctx, d.rebind(q), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []Row{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		r := Row{}
		for i, c := range cols {
			if b, ok := vals[i].([]byte); ok {
				r[c] = string(b)
			} else {
				r[c] = vals[i]
			}
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if key != "" {
		d.cacheSave(key, out)
	}
	return out, nil
}

func (d *DB) TableExists(table string) bool {
	_, err := d.Select("*").Limit(1).Get(table)
	return err == nil
}
