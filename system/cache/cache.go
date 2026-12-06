// Package cache = driver cache CI3: file, redis, memcached, memory (pengganti apc/apcu/wincache), dummy.
package cache

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

// Store: ttl <= 0 berarti tanpa kedaluwarsa.
type Store interface {
	Get(key string) ([]byte, bool)
	Save(key string, val []byte, ttl time.Duration) error
	Delete(key string) error
}

type item struct {
	V   []byte
	Exp time.Time
}

func (i item) dead() bool { return !i.Exp.IsZero() && time.Now().After(i.Exp) }
func expiry(ttl time.Duration) time.Time {
	if ttl <= 0 {
		return time.Time{}
	}
	return time.Now().Add(ttl)
}

type Memory struct{ m sync.Map }

func NewMemory() *Memory { return &Memory{} }
func (c *Memory) Get(k string) ([]byte, bool) {
	v, ok := c.m.Load(k)
	if !ok {
		return nil, false
	}
	if v.(item).dead() {
		c.m.Delete(k)
		return nil, false
	}
	return v.(item).V, true
}
func (c *Memory) Save(k string, v []byte, ttl time.Duration) error {
	c.m.Store(k, item{append([]byte(nil), v...), expiry(ttl)})
	return nil
}
func (c *Memory) Delete(k string) error { c.m.Delete(k); return nil }

type File struct{ Dir string }

func NewFile(dir string) (*File, error) { return &File{dir}, os.MkdirAll(dir, 0o700) }
func (c *File) path(k string) string {
	h := sha256.Sum256([]byte(k))
	return filepath.Join(c.Dir, hex.EncodeToString(h[:]))
}
func (c *File) Get(k string) ([]byte, bool) {
	b, err := os.ReadFile(c.path(k))
	if err != nil {
		return nil, false
	}
	var i item
	if json.Unmarshal(b, &i) != nil || i.dead() {
		os.Remove(c.path(k))
		return nil, false
	}
	return i.V, true
}
func (c *File) Save(k string, v []byte, ttl time.Duration) error {
	b, err := json.Marshal(item{v, expiry(ttl)})
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(c.Dir, "tmp-*")
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		os.Remove(f.Name())
		if werr != nil {
			return werr
		}
		return cerr
	}
	return os.Rename(f.Name(), c.path(k))
}
func (c *File) Delete(k string) error {
	if err := os.Remove(c.path(k)); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

type Redis struct {
	C      *redis.Client
	Prefix string
}

func NewRedis(url, prefix string) (*Redis, error) {
	o, err := redis.ParseURL(url)
	if err != nil {
		return nil, err
	}
	c := redis.NewClient(o)
	return &Redis{c, prefix}, c.Ping(context.Background()).Err()
}
func (c *Redis) Get(k string) ([]byte, bool) {
	b, err := c.C.Get(context.Background(), c.Prefix+k).Bytes()
	return b, err == nil
}
func (c *Redis) Save(k string, v []byte, ttl time.Duration) error {
	if ttl < 0 {
		ttl = 0
	}
	return c.C.Set(context.Background(), c.Prefix+k, v, ttl).Err()
}
func (c *Redis) Delete(k string) error { return c.C.Del(context.Background(), c.Prefix+k).Err() }

type Dummy struct{}

func (Dummy) Get(string) ([]byte, bool)                { return nil, false }
func (Dummy) Save(string, []byte, time.Duration) error { return nil }
func (Dummy) Delete(string) error                      { return nil }
