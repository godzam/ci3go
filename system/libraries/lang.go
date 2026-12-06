package libraries

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
)

// Lang = library language: file JSON di {Dir}/{idiom}/{nama}.json.
type Lang struct {
	Dir, Idiom string
	lines      map[string]string
}

var langName = regexp.MustCompile(`^[a-z0-9_-]+$`)

func (l *Lang) Load(name string) error {
	idiom := l.Idiom
	if idiom == "" {
		idiom = "indonesian"
	}
	if !langName.MatchString(name) || !langName.MatchString(idiom) {
		return errors.New("lang: nama berkas tidak valid")
	}
	b, err := os.ReadFile(filepath.Join(l.Dir, idiom, name+".json"))
	if err != nil {
		return err
	}
	if l.lines == nil {
		l.lines = map[string]string{}
	}
	return json.Unmarshal(b, &l.lines)
}

// Line mengembalikan kalimat, atau kuncinya sendiri bila tidak ada.
func (l *Lang) Line(key string) string {
	if v, ok := l.lines[key]; ok {
		return v
	}
	return key
}
