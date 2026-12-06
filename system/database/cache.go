package database

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// CacheStore dipenuhi semua driver system/cache.
type CacheStore interface {
	Get(key string) ([]byte, bool)
	Save(key string, value []byte, ttl time.Duration) error
	Delete(key string) error
}

type queryCache struct {
	store CacheStore
	ttl   time.Duration
}

const cacheGeneration = "dbcache:generation"

func init() { gob.Register(time.Time{}) }

// Cached = cache_on(): hasil SELECT lewat Query disimpan di store.
// Pakai satu store/prefix per database. Panggil CacheDeleteAll setelah menulis.
func (d *DB) Cached(store CacheStore, ttl time.Duration) *DB {
	c := *d
	c.cache = &queryCache{store, ttl}
	return &c
}

// CacheDeleteAll = cache_delete_all().
func CacheDeleteAll(store CacheStore) error {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	return store.Save(cacheGeneration, []byte(hex.EncodeToString(b)), 0)
}

func (d *DB) cacheKey(q string, args []any) string {
	if d.cache == nil || d.inTransaction() {
		return ""
	}
	head := strings.ToUpper(strings.TrimSpace(q))
	if !strings.HasPrefix(head, "SELECT") || strings.Contains(head, "FOR UPDATE") {
		return ""
	}
	gen, _ := d.cache.store.Get(cacheGeneration)
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s", gen, d.Driver, q)
	for _, a := range args {
		fmt.Fprintf(h, "\x00%T:%v", a, a)
	}
	return "dbcache:" + hex.EncodeToString(h.Sum(nil))
}

func (d *DB) cacheLoad(key string) ([]Row, bool) {
	b, ok := d.cache.store.Get(key)
	if !ok {
		return nil, false
	}
	var rows []map[string]any
	if gob.NewDecoder(bytes.NewReader(b)).Decode(&rows) != nil {
		return nil, false
	}
	out := make([]Row, len(rows))
	for i, r := range rows {
		out[i] = Row(r)
	}
	return out, true
}

// Kegagalan menyimpan cache tidak menggagalkan query.
func (d *DB) cacheSave(key string, rows []Row) {
	plain := make([]map[string]any, len(rows))
	for i, r := range rows {
		plain[i] = r
	}
	var b bytes.Buffer
	if gob.NewEncoder(&b).Encode(plain) == nil {
		_ = d.cache.store.Save(key, b.Bytes(), d.cache.ttl)
	}
}
