// Package session = Session library CI3. Penyimpanan memakai cache.Store
// (file, redis, memory) atau tabel database.
package session

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"regexp"
	"time"

	"github.com/godzam/ci3go/system/cache"
	"github.com/godzam/ci3go/system/database"
)

type Manager struct {
	Store  cache.Store
	Cookie string
	TTL    time.Duration
	Secure bool
}

type data struct {
	Values map[string]string `json:"v"`
	Flash  map[string]string `json:"f"`
}

type Session struct {
	m         *Manager
	id        string
	d         data
	old       map[string]string
	dirty     bool
	existing  bool
	destroyed []string
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func Token() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func (m *Manager) Start(r *http.Request) *Session {
	s := &Session{m: m}
	if c, err := r.Cookie(m.Cookie); err == nil && idRe.MatchString(c.Value) {
		if b, ok := m.Store.Get("sess:" + c.Value); ok && json.Unmarshal(b, &s.d) == nil {
			s.id, s.existing = c.Value, true
		}
	}
	if s.id == "" {
		s.id = Token() // id dari klien yang tidak dikenal tidak pernah dipakai
	}
	if s.d.Values == nil {
		s.d.Values = map[string]string{}
	}
	s.old, s.d.Flash = s.d.Flash, map[string]string{}
	s.dirty = len(s.old) > 0
	return s
}

func (s *Session) Userdata(k string) string  { return s.d.Values[k] }
func (s *Session) SetUserdata(k, v string)   { s.d.Values[k] = v; s.dirty = true }
func (s *Session) UnsetUserdata(k string)    { delete(s.d.Values, k); s.dirty = true }
func (s *Session) SetFlashdata(k, v string)  { s.d.Flash[k] = v; s.dirty = true }
func (s *Session) Flashdata(k string) string { return s.old[k] }

// Anonymous true bila session tidak menyimpan data selain token CSRF.
func (s *Session) Anonymous() bool {
	n := len(s.d.Values)
	if _, ok := s.d.Values["_csrf"]; ok {
		n--
	}
	return n == 0 && len(s.d.Flash) == 0 && len(s.old) == 0
}

// Regenerate = sess_regenerate(TRUE). Wajib setelah login.
func (s *Session) Regenerate() {
	s.destroyed = append(s.destroyed, s.id)
	s.id, s.dirty, s.existing = Token(), true, false
}

func (s *Session) Destroy() {
	s.Regenerate()
	s.d = data{Values: map[string]string{}, Flash: map[string]string{}}
}

// Save dipanggil sebelum header respons dikirim.
func (s *Session) Save(w http.ResponseWriter) error {
	for _, id := range s.destroyed {
		if err := s.m.Store.Delete("sess:" + id); err != nil {
			return err
		}
	}
	if !s.dirty && !s.existing {
		return nil
	}
	b, err := json.Marshal(s.d)
	if err != nil {
		return err
	}
	if err := s.m.Store.Save("sess:"+s.id, b, s.m.TTL); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: s.m.Cookie, Value: s.id, Path: "/", HttpOnly: true,
		Secure: s.m.Secure, SameSite: http.SameSiteLaxMode, MaxAge: int(s.m.TTL.Seconds())})
	return nil
}

// DBStore = driver session/cache database (tabel ci3go_store).
type DBStore struct{ DB *database.DB }

func NewDBStore(db *database.DB) (*DBStore, error) {
	return &DBStore{db}, db.CreateTable("ci3go_store", []database.Field{
		{Name: "id", Type: "VARCHAR", Constraint: "128"},
		{Name: "data", Type: "TEXT"},
		{Name: "expires", Type: "BIGINT"},
	}, "id")
}
func (s *DBStore) Get(k string) ([]byte, bool) {
	r, err := s.DB.Where("id", k).Row("ci3go_store")
	if err != nil || r == nil {
		return nil, false
	}
	if e := r.Int("expires"); e > 0 && e < time.Now().Unix() {
		s.Delete(k)
		return nil, false
	}
	return []byte(r.String("data")), true
}
func (s *DBStore) Save(k string, v []byte, ttl time.Duration) error {
	var exp int64
	if ttl > 0 {
		exp = time.Now().Add(ttl).Unix()
	}
	return s.DB.Transaction(func(tx *database.DB) error {
		n, err := tx.Where("id", k).CountAllResults("ci3go_store")
		if err != nil {
			return err
		}
		row := database.Row{"data": string(v), "expires": exp}
		if n > 0 {
			_, err = tx.Where("id", k).Update("ci3go_store", row)
			return err
		}
		row["id"] = k
		_, err = tx.Insert("ci3go_store", row)
		return err
	})
}
func (s *DBStore) Delete(k string) error {
	_, err := s.DB.Where("id", k).Delete("ci3go_store")
	return err
}
