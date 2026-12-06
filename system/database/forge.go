package database

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Field = definisi kolom dbforge.
type Field struct {
	Name, Type    string
	Constraint    string
	Null, AutoInc bool
	Unsigned      bool
	Default       any
}

func (d *DB) columnSQL(q *Query, f Field) (string, error) {
	t := strings.ToUpper(f.Type)
	switch t {
	case "INT", "BIGINT", "SMALLINT", "TINYINT", "VARCHAR", "CHAR", "TEXT", "LONGTEXT", "DATETIME", "DATE", "TIMESTAMP", "DECIMAL", "FLOAT", "DOUBLE", "BOOLEAN", "BLOB":
	default:
		return "", fmt.Errorf("forge: tipe %q tidak dikenal", f.Type)
	}
	if strings.Trim(f.Constraint, "0123456789,") != "" {
		return "", fmt.Errorf("forge: constraint tidak valid")
	}
	if f.AutoInc {
		switch d.Driver {
		case "sqlite3":
			return q.ident(f.Name) + " INTEGER PRIMARY KEY AUTOINCREMENT", q.err
		case "postgre":
			return q.ident(f.Name) + " BIGSERIAL", q.err
		}
	}
	if d.Driver == "postgre" {
		switch t {
		case "DATETIME":
			t = "TIMESTAMP"
		case "TINYINT":
			t = "SMALLINT"
		case "LONGTEXT":
			t = "TEXT"
		case "DOUBLE":
			t = "DOUBLE PRECISION"
		case "BLOB":
			t = "BYTEA"
		}
	}
	s := q.ident(f.Name) + " " + t
	isInt := strings.HasSuffix(strings.ToUpper(f.Type), "INT")
	if f.Constraint != "" && !(isInt && d.Driver != "mysql") {
		s += "(" + f.Constraint + ")"
	}
	if f.Unsigned && d.Driver == "mysql" {
		s += " UNSIGNED"
	}
	if !f.Null {
		s += " NOT NULL"
	}
	switch v := f.Default.(type) {
	case nil:
	case int, int64, float64:
		s += fmt.Sprintf(" DEFAULT %v", v)
	case string:
		s += " DEFAULT '" + strings.ReplaceAll(strings.ReplaceAll(v, `\`, ""), "'", "''") + "'"
	default:
		return "", fmt.Errorf("forge: default tidak didukung")
	}
	if f.AutoInc {
		s += " AUTO_INCREMENT"
	}
	return s, q.err
}

// CreateTable = dbforge->create_table($name, TRUE).
func (d *DB) CreateTable(name string, fields []Field, primary ...string) error {
	q := d.New()
	var parts []string
	inline := false
	for _, f := range fields {
		s, err := d.columnSQL(q, f)
		if err != nil {
			return err
		}
		parts = append(parts, s)
		inline = inline || (f.AutoInc && d.Driver == "sqlite3")
	}
	if len(primary) > 0 && !inline {
		cols := make([]string, len(primary))
		for i, p := range primary {
			cols[i] = q.ident(p)
		}
		parts = append(parts, "PRIMARY KEY ("+strings.Join(cols, ", ")+")")
	}
	s := "CREATE TABLE IF NOT EXISTS " + q.ident(name) + " (" + strings.Join(parts, ", ") + ")"
	if q.err != nil {
		return q.err
	}
	_, err := d.Exec(s)
	return err
}

func (d *DB) CreateIndex(name, table string, unique bool, cols ...string) error {
	q := d.New()
	c := make([]string, len(cols))
	for i, v := range cols {
		c[i] = q.ident(v)
	}
	u := ""
	if unique {
		u = "UNIQUE "
	}
	s := "CREATE " + u + "INDEX " + q.ident(name) + " ON " + q.ident(table) + " (" + strings.Join(c, ", ") + ")"
	if q.err != nil {
		return q.err
	}
	_, err := d.Exec(s)
	return err
}

func (d *DB) DropTable(name string) error {
	q := d.New()
	s := "DROP TABLE IF EXISTS " + q.ident(name)
	if q.err != nil {
		return q.err
	}
	_, err := d.Exec(s)
	return err
}

// FieldExists = $this->db->field_exists().
func (d *DB) FieldExists(column, table string) bool {
	var q string
	switch d.Driver {
	case "sqlite3":
		q = "SELECT COUNT(*) AS n FROM pragma_table_info(?) WHERE name = ?"
	case "postgre":
		q = "SELECT COUNT(*) AS n FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = ? AND column_name = ?"
	default:
		q = "SELECT COUNT(*) AS n FROM information_schema.columns WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?"
	}
	rows, err := d.Query(q, table, column)
	return err == nil && len(rows) == 1 && rows[0].Int("n") > 0
}

// AddColumn = dbforge->add_column(). Kolom NOT NULL harus punya Default.
func (d *DB) AddColumn(table string, f Field) error {
	q := d.New()
	col, err := d.columnSQL(q, f)
	if err != nil {
		return err
	}
	s := "ALTER TABLE " + q.ident(table) + " ADD COLUMN " + col
	if q.err != nil {
		return q.err
	}
	_, err = d.Exec(s)
	return err
}

type Migration struct {
	Version  int64
	Up, Down func(*DB) error
}

// Migrate memakai tabel "migrations" (kolom version) seperti CI3,
// sehingga database lama tidak mengulang migrasi yang sudah jalan.
func (d *DB) Migrate(list []Migration) error {
	if err := d.CreateTable("migrations", []Field{{Name: "version", Type: "BIGINT"}}); err != nil {
		return err
	}
	row, err := d.New().Row("migrations")
	if err != nil {
		return err
	}
	if row == nil {
		if _, err := d.Insert("migrations", Row{"version": 0}); err != nil {
			return err
		}
		row = Row{"version": 0}
	}
	current := row.Int("version")
	sort.Slice(list, func(i, j int) bool { return list[i].Version < list[j].Version })
	for _, m := range list {
		if m.Version <= current {
			continue
		}
		if err := m.Up(d); err != nil {
			return fmt.Errorf("migrasi %d: %w", m.Version, err)
		}
		if _, err := d.Where("version", current).Update("migrations", Row{"version": m.Version}); err != nil {
			return err
		}
		current = m.Version
	}
	return nil
}

func (d *DB) alter(table string, build func(q *Query, name string) (string, error)) error {
	q := d.New()
	name := q.ident(table)
	s, err := build(q, name)
	if err := errors.Join(err, q.err); err != nil {
		return err
	}
	_, err = d.Exec(s)
	return err
}

// DropColumn = dbforge->drop_column().
func (d *DB) DropColumn(table, column string) error {
	return d.alter(table, func(q *Query, name string) (string, error) {
		return "ALTER TABLE " + name + " DROP COLUMN " + q.ident(column), nil
	})
}

func (d *DB) RenameColumn(table, from, to string) error {
	return d.alter(table, func(q *Query, name string) (string, error) {
		return "ALTER TABLE " + name + " RENAME COLUMN " + q.ident(from) + " TO " + q.ident(to), nil
	})
}

// RenameTable = dbforge->rename_table().
func (d *DB) RenameTable(from, to string) error {
	return d.alter(from, func(q *Query, name string) (string, error) {
		return "ALTER TABLE " + name + " RENAME TO " + q.ident(to), nil
	})
}

// ModifyColumn = dbforge->modify_column(). SQLite tidak mendukung ubah tipe kolom.
// Di PostgreSQL hanya tipe dan NULL/NOT NULL yang diubah.
func (d *DB) ModifyColumn(table string, f Field) error {
	if d.Driver == "sqlite3" {
		return errors.New("forge: SQLite tidak mendukung modify column")
	}
	return d.alter(table, func(q *Query, name string) (string, error) {
		f.AutoInc = false
		def, err := d.columnSQL(q, f)
		if err != nil || d.Driver == "mysql" {
			return "ALTER TABLE " + name + " MODIFY COLUMN " + def, err
		}
		col := q.ident(f.Name)
		kind := strings.TrimPrefix(def, col+" ")
		if i := strings.Index(kind, " NOT NULL"); i >= 0 {
			kind = kind[:i]
		} else if i := strings.Index(kind, " DEFAULT "); i >= 0 {
			kind = kind[:i]
		}
		null := " SET NOT NULL"
		if f.Null {
			null = " DROP NOT NULL"
		}
		return "ALTER TABLE " + name + " ALTER COLUMN " + col + " TYPE " + kind + ", ALTER COLUMN " + col + null, nil
	})
}

// CreateDatabase / DropDatabase = dbforge (MySQL dan PostgreSQL).
func (d *DB) database(verb, name string) error {
	if d.Driver == "sqlite3" {
		return errors.New("forge: SQLite memakai satu berkas per database")
	}
	q := d.New()
	s := verb + " DATABASE " + q.ident(name)
	if q.err != nil || strings.Contains(name, ".") {
		return errors.Join(q.err, fmt.Errorf("forge: nama database %q tidak valid", name))
	}
	_, err := d.Exec(s)
	return err
}
func (d *DB) CreateDatabase(name string) error { return d.database("CREATE", name) }
func (d *DB) DropDatabase(name string) error   { return d.database("DROP", name) }
