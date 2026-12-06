package database

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// WithLock menjalankan fn sambil memegang kunci antar-server (GET_LOCK di MySQL,
// advisory lock di PostgreSQL), mis. agar hanya satu server menjalankan migrasi.
// SQLite dipakai satu proses, jadi fn langsung dijalankan.
func (d *DB) WithLock(name string, wait time.Duration, fn func() error) (err error) {
	if d.Driver == "sqlite3" {
		return fn()
	}
	ctx, cancel := context.WithTimeout(d.ctx, wait+5*time.Second)
	defer cancel()
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, conn.Close()) }()
	if d.Driver == "mysql" {
		var got int
		if err := conn.QueryRowContext(ctx, "SELECT COALESCE(GET_LOCK(?, ?), 0)", name, int(wait.Seconds())).Scan(&got); err != nil {
			return err
		}
		if got != 1 {
			return fmt.Errorf("database: kunci %q sedang dipakai server lain", name)
		}
		defer func() {
			_, e := conn.ExecContext(context.Background(), "SELECT RELEASE_LOCK(?)", name)
			err = errors.Join(err, e)
		}()
		return fn()
	}
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock(hashtext($1))", name); err != nil {
		return fmt.Errorf("database: kunci %q sedang dipakai server lain: %w", name, err)
	}
	defer func() {
		_, e := conn.ExecContext(context.Background(), "SELECT pg_advisory_unlock(hashtext($1))", name)
		err = errors.Join(err, e)
	}()
	return fn()
}
