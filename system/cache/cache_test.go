package cache

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestDrivers(t *testing.T) {
	file, err := NewFile(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	drivers := map[string]Store{"memory": NewMemory(), "file": file}
	if a := os.Getenv("MEMCACHED_TEST"); a != "" {
		m, err := NewMemcached(a, "tes:")
		if err != nil {
			t.Fatal(err)
		}
		drivers["memcached"] = m
	}
	if a := os.Getenv("REDIS_TEST"); a != "" {
		r, err := NewRedis(a, "tes:")
		if err != nil {
			t.Fatal(err)
		}
		drivers["redis"] = r
	}
	key := "kunci dengan spasi " + strings.Repeat("x", 400)
	for name, s := range drivers {
		if err := s.Save(key, []byte("isi"), time.Minute); err != nil {
			t.Fatal(name, err)
		}
		if v, ok := s.Get(key); !ok || string(v) != "isi" {
			t.Fatal(name, "get")
		}
		if err := s.Save("lama", []byte("1"), 60*24*time.Hour); err != nil {
			t.Fatal(name, err)
		}
		if _, ok := s.Get("lama"); !ok {
			t.Fatal(name, "ttl panjang hilang")
		}
		for range 2 { // hapus kunci yang sudah tidak ada bukan error
			if err := s.Delete(key); err != nil {
				t.Fatal(name, err)
			}
		}
		if _, ok := s.Get(key); ok {
			t.Fatal(name, "masih ada")
		}
	}
}
