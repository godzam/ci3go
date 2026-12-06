package database

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// utility.go = $this->dbutil.

// ListTables = list_tables().
func (d *DB) ListTables() ([]string, error) {
	var q string
	switch d.Driver {
	case "sqlite3":
		q = "SELECT name AS t FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name"
	case "postgre":
		q = "SELECT table_name AS t FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY table_name"
	default:
		q = "SELECT table_name AS t FROM information_schema.tables WHERE table_schema = DATABASE() AND table_type = 'BASE TABLE' ORDER BY table_name"
	}
	return d.column(q)
}

// ListFields = list_fields($table).
func (d *DB) ListFields(table string) ([]string, error) {
	var q string
	switch d.Driver {
	case "sqlite3":
		q = "SELECT name AS t FROM pragma_table_info(?)"
	case "postgre":
		q = "SELECT column_name AS t FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? ORDER BY ordinal_position"
	default:
		q = "SELECT column_name AS t FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? ORDER BY ordinal_position"
	}
	return d.column(q, table)
}

func (d *DB) column(q string, args ...any) ([]string, error) {
	rows, err := d.Query(q, args...)
	if err != nil {
		return nil, err
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.String("t")
	}
	return out, nil
}

// OptimizeTable = optimize_table().
func (d *DB) OptimizeTable(table string) error {
	q := d.New()
	name := q.ident(table)
	if q.err != nil {
		return q.err
	}
	var s string
	switch d.Driver {
	case "sqlite3":
		s = "VACUUM" // SQLite hanya bisa seluruh berkas
	case "postgre":
		s = "VACUUM ANALYZE " + name
	default:
		s = "OPTIMIZE TABLE " + name
	}
	_, err := d.Query(s)
	return err
}

// RepairTable = repair_table(): hanya MySQL.
func (d *DB) RepairTable(table string) error {
	if d.Driver != "mysql" {
		return errors.New("database: repair table hanya untuk MySQL")
	}
	q := d.New()
	name := q.ident(table)
	if q.err != nil {
		return q.err
	}
	_, err := d.Query("REPAIR TABLE " + name)
	return err
}

// each menjalankan query dengan urutan kolom dipertahankan.
func (d *DB) each(query string, args []any, head func([]string) error, row func([]any) error) (err error) {
	defer d.trace(query, time.Now())
	rows, err := d.ex.QueryContext(d.ctx, d.rebind(query), args...)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, rows.Close()) }()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	if err := head(cols); err != nil {
		return err
	}
	vals, ptrs := make([]any, len(cols)), make([]any, len(cols))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return err
		}
		if err := row(vals); err != nil {
			return err
		}
	}
	return rows.Err()
}

func text(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case []byte:
		return string(x)
	case time.Time:
		return x.Format("2006-01-02 15:04:05")
	}
	return fmt.Sprint(v)
}

// CSVFromQuery = csv_from_result(). Sel yang bisa dibaca sebagai rumus diberi tanda '.
func (d *DB) CSVFromQuery(w io.Writer, delimiter rune, query string, args ...any) error {
	c := csv.NewWriter(w)
	if delimiter != 0 {
		c.Comma = delimiter
	}
	c.UseCRLF = true
	safe := func(s string) string {
		if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
			if _, err := strconv.ParseFloat(s, 64); err != nil {
				return "'" + s
			}
		}
		return s
	}
	err := d.each(query, args, func(cols []string) error { return c.Write(cols) }, func(v []any) error {
		out := make([]string, len(v))
		for i := range v {
			out[i] = safe(text(v[i]))
		}
		return c.Write(out)
	})
	c.Flush()
	return errors.Join(err, c.Error())
}

var xmlName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// XMLFromQuery = xml_from_result().
func (d *DB) XMLFromQuery(w io.Writer, root, element, query string, args ...any) error {
	if root == "" {
		root = "root"
	}
	if element == "" {
		element = "element"
	}
	if !xmlName.MatchString(root) || !xmlName.MatchString(element) {
		return errors.New("database: nama elemen XML tidak valid")
	}
	b := bufio.NewWriter(w)
	var cols []string
	err := d.each(query, args, func(c []string) error {
		for _, n := range c {
			if !xmlName.MatchString(n) {
				n = "field"
			}
			cols = append(cols, n)
		}
		_, err := fmt.Fprintf(b, "%s<%s>\n", xml.Header, root)
		return err
	}, func(v []any) error {
		fmt.Fprintf(b, "\t<%s>\n", element)
		for i := range v {
			fmt.Fprintf(b, "\t\t<%s>", cols[i])
			if err := xml.EscapeText(b, []byte(text(v[i]))); err != nil {
				return err
			}
			fmt.Fprintf(b, "</%s>\n", cols[i])
		}
		_, err := fmt.Fprintf(b, "\t</%s>\n", element)
		return err
	})
	if err != nil {
		return err
	}
	fmt.Fprintf(b, "</%s>\n", root)
	return b.Flush()
}

func (d *DB) literal(v any) string {
	quote := func(s string) string {
		if !utf8.ValidString(s) {
			return "X'" + hex.EncodeToString([]byte(s)) + "'"
		}
		if d.Driver == "mysql" {
			return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`, "\x00", `\0`, "\n", `\n`, "\r", `\r`, "\x1a", `\Z`).Replace(s) + "'"
		}
		return "'" + strings.ReplaceAll(s, "'", "''") + "'"
	}
	switch x := v.(type) {
	case nil:
		return "NULL"
	case int64, float64, int32, float32, uint64:
		return fmt.Sprint(x)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case []byte:
		return quote(string(x))
	}
	return quote(text(v))
}

// Backup = backup(): dump SQL (skema + data). Seperti CI3 untuk MySQL, ditambah
// SQLite. Untuk PostgreSQL gunakan pg_dump. tables kosong = semua tabel.
func (d *DB) Backup(w io.Writer, tables ...string) error {
	if d.Driver == "postgre" {
		return errors.New("database: backup PostgreSQL gunakan pg_dump")
	}
	if len(tables) == 0 {
		var err error
		if tables, err = d.ListTables(); err != nil {
			return err
		}
	}
	var out bytes.Buffer
	if d.Driver == "mysql" {
		out.WriteString("SET FOREIGN_KEY_CHECKS=0;\n")
	}
	for _, t := range tables {
		q := d.New()
		name := q.ident(t)
		if q.err != nil {
			return q.err
		}
		var ddl string
		if d.Driver == "mysql" {
			rows, err := d.Query("SHOW CREATE TABLE " + name)
			if err != nil {
				return err
			}
			if len(rows) == 1 {
				ddl = rows[0].String("Create Table")
			}
		} else {
			rows, err := d.Query("SELECT sql AS s FROM sqlite_master WHERE type = 'table' AND name = ?", t)
			if err != nil {
				return err
			}
			if len(rows) == 1 {
				ddl = rows[0].String("s")
			}
		}
		if ddl == "" {
			return fmt.Errorf("database: tabel %q tidak ditemukan", t)
		}
		fmt.Fprintf(&out, "DROP TABLE IF EXISTS %s;\n%s;\n", name, ddl)
		var insert string
		err := d.each("SELECT * FROM "+name, nil, func(cols []string) error {
			for i, c := range cols {
				cols[i] = q.ident(c)
			}
			insert = "INSERT INTO " + name + " (" + strings.Join(cols, ", ") + ") VALUES "
			return q.err
		}, func(v []any) error {
			parts := make([]string, len(v))
			for i := range v {
				parts[i] = d.literal(v[i])
			}
			out.WriteString(insert + "(" + strings.Join(parts, ", ") + ");\n")
			if out.Len() < 1<<20 {
				return nil
			}
			_, err := out.WriteTo(w)
			return err
		})
		if err != nil {
			return err
		}
		if d.Driver == "sqlite3" { // indeks tabel
			idx, err := d.Query("SELECT sql AS s FROM sqlite_master WHERE type = 'index' AND tbl_name = ? AND sql IS NOT NULL", t)
			if err != nil {
				return err
			}
			for _, r := range idx {
				out.WriteString(r.String("s") + ";\n")
			}
		}
	}
	if d.Driver == "mysql" {
		out.WriteString("SET FOREIGN_KEY_CHECKS=1;\n")
	}
	_, err := out.WriteTo(w)
	return err
}
