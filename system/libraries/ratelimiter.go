package libraries

import (
	"encoding/json"
	"log"
	"sync"
	"time"

	"github.com/godzam/ci3go/system/cache"
)

var rateMu sync.Mutex

// RateLimiter = jendela waktu tetap di atas cache.Store.
type RateLimiter struct{ Store cache.Store }

type bucket struct {
	N     int
	Reset time.Time
}

func (r RateLimiter) read(key string) bucket {
	var b bucket
	if v, ok := r.Store.Get("rate:" + key); ok && json.Unmarshal(v, &b) != nil {
		b = bucket{}
	}
	if !b.Reset.After(time.Now()) {
		b = bucket{}
	}
	return b
}

// Attempt mencatat satu percobaan; false bila sudah melewati batas.
func (r RateLimiter) Attempt(key string, max int, window time.Duration) bool {
	rateMu.Lock()
	defer rateMu.Unlock()
	b := r.read(key)
	if b.Reset.IsZero() {
		b.Reset = time.Now().Add(window)
	}
	if b.N >= max {
		return false
	}
	b.N++
	v, err := json.Marshal(b)
	if err == nil {
		err = r.Store.Save("rate:"+key, v, time.Until(b.Reset))
	}
	if err != nil {
		log.Printf("ratelimiter: %v", err)
	}
	return true
}

func (r RateLimiter) RetryAfter(key string) time.Duration {
	if b := r.read(key); !b.Reset.IsZero() {
		return time.Until(b.Reset)
	}
	return 0
}

func (r RateLimiter) Reset(key string) {
	if err := r.Store.Delete("rate:" + key); err != nil {
		log.Printf("ratelimiter: %v", err)
	}
}
