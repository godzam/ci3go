package database

import (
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
