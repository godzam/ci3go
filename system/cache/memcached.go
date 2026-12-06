package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/bradfitz/gomemcache/memcache"
)

// Memcached = driver cache/session memcached.
type Memcached struct {
	C      *memcache.Client
	Prefix string
}

// NewMemcached: addrs "host:11211,host2:11211".
func NewMemcached(addrs, prefix string) (*Memcached, error) {
	c := memcache.New(strings.Split(addrs, ",")...)
	c.Timeout = 2 * time.Second
	return &Memcached{c, prefix}, c.Ping()
}

// Kunci di-hash: memcached menolak spasi dan kunci di atas 250 byte.
func (c *Memcached) key(k string) string {
	h := sha256.Sum256([]byte(k))
	return c.Prefix + hex.EncodeToString(h[:])
}

func (c *Memcached) Get(k string) ([]byte, bool) {
	i, err := c.C.Get(c.key(k))
	if err != nil {
		return nil, false
	}
	return i.Value, true
}

func (c *Memcached) Save(k string, v []byte, ttl time.Duration) error {
	exp := int32(0)
	if ttl > 0 {
		if ttl > 30*24*time.Hour { // di atas 30 hari memcached menganggapnya timestamp
			exp = int32(time.Now().Add(ttl).Unix())
		} else {
			exp = int32(max(ttl/time.Second, 1))
		}
	}
	return c.C.Set(&memcache.Item{Key: c.key(k), Value: v, Expiration: exp})
}

func (c *Memcached) Delete(k string) error {
	if err := c.C.Delete(c.key(k)); err != nil && !errors.Is(err, memcache.ErrCacheMiss) {
		return err
	}
	return nil
}
