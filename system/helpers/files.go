package helpers

import (
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// file helper

// WriteFile = write_file(); appendData true seperti mode "a".
func WriteFile(path string, data []byte, appendData bool) (err error) {
	flag := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	if appendData {
		flag = os.O_CREATE | os.O_WRONLY | os.O_APPEND
	}
	f, err := os.OpenFile(path, flag, 0o640)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	_, err = f.Write(data)
	return err
}

// FileInfo = get_file_info().
type FileInfo struct {
	Name, Path string
	Size       int64
	Modified   time.Time
	Mode       fs.FileMode
	IsDir      bool
}

func GetFileInfo(path string) (FileInfo, error) {
	s, err := os.Stat(path)
	if err != nil {
		return FileInfo{}, err
	}
	return FileInfo{s.Name(), path, s.Size(), s.ModTime(), s.Mode(), s.IsDir()}, nil
}

// GetFilenames mendaftar file (rekursif) relatif terhadap dir.
func GetFilenames(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		out = append(out, filepath.ToSlash(rel))
		return err
	})
	return out, err
}

// DeleteFiles menghapus isi dir (bukan dir itu sendiri).
func DeleteFiles(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return err
		}
	}
	return nil
}

func GetMimeByExtension(name string) string {
	return mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
}

func OctalPermissions(m fs.FileMode) string { return fmt.Sprintf("%03o", m.Perm()) }

// directory helper

// Entry = satu simpul directory_map().
type Entry struct {
	Name     string
	Dir      bool
	Children []Entry
}

// DirectoryMap membaca isi folder; depth 0 = tanpa batas.
func DirectoryMap(dir string, depth int, hidden bool) ([]Entry, error) {
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var out []Entry
	for _, e := range list {
		if !hidden && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		x := Entry{Name: e.Name(), Dir: e.IsDir()}
		if x.Dir && depth != 1 {
			if x.Children, err = DirectoryMap(filepath.Join(dir, e.Name()), max(depth-1, 0), hidden); err != nil {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// path helper

// SetRealpath mengubah ke path absolut; mustExist true menolak path yang tidak ada.
func SetRealpath(p string, mustExist bool) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	if mustExist {
		return filepath.EvalSymlinks(abs)
	}
	return abs, nil
}

// download helper

// ForceDownload mengirim data sebagai file unduhan.
func ForceDownload(w http.ResponseWriter, name string, data []byte) error {
	name = SanitizeFilename(name)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, err := w.Write(data)
	return err
}

// cookie helper

// SetCookie = set_cookie(); HttpOnly dan SameSite=Lax. ttl <= 0 berarti cookie session.
func SetCookie(w http.ResponseWriter, name, value string, ttl time.Duration, secure bool) {
	c := &http.Cookie{Name: name, Value: url.QueryEscape(value), Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode}
	if ttl > 0 {
		c.MaxAge, c.Expires = int(ttl.Seconds()), time.Now().Add(ttl)
	}
	http.SetCookie(w, c)
}

func GetCookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	v, err := url.QueryUnescape(c.Value)
	if err != nil {
		return ""
	}
	return v
}

func DeleteCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Path: "/", MaxAge: -1, Expires: time.Unix(0, 0)})
}
