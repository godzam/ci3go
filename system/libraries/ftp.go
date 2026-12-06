package libraries

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"os"
	"path"
	"time"

	"github.com/jlaffaye/ftp"
)

// FTP = library ftp CI3 (mode pasif). TLS true memakai FTPS eksplisit.
type FTP struct {
	Host, Port, User, Password string
	TLS                        bool
	conn                       *ftp.ServerConn
}

func (f *FTP) Connect() error {
	port := f.Port
	if port == "" {
		port = "21"
	}
	opts := []ftp.DialOption{ftp.DialWithTimeout(15 * time.Second)}
	if f.TLS {
		opts = append(opts, ftp.DialWithExplicitTLS(&tls.Config{ServerName: f.Host, MinVersion: tls.VersionTLS12}))
	}
	c, err := ftp.Dial(net.JoinHostPort(f.Host, port), opts...)
	if err != nil {
		return err
	}
	if err := c.Login(f.User, f.Password); err != nil {
		return errors.Join(err, c.Quit())
	}
	f.conn = c
	return nil
}

var errNotConnected = errors.New("ftp: belum tersambung")

func (f *FTP) ready() error {
	if f.conn == nil {
		return errNotConnected
	}
	return nil
}

func (f *FTP) Upload(local, remote string) (err error) {
	if err := f.ready(); err != nil {
		return err
	}
	r, err := os.Open(local)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	return f.conn.Stor(remote, r)
}

func (f *FTP) Download(remote, local string) (err error) {
	if err := f.ready(); err != nil {
		return err
	}
	r, err := f.conn.Retr(remote)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	w, err := os.Create(local)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, w.Close()) }()
	_, err = io.Copy(w, r)
	return err
}

func (f *FTP) Mkdir(dir string) error {
	if err := f.ready(); err != nil {
		return err
	}
	return f.conn.MakeDir(dir)
}

func (f *FTP) Rename(from, to string) error {
	if err := f.ready(); err != nil {
		return err
	}
	return f.conn.Rename(from, to)
}

func (f *FTP) DeleteFile(p string) error {
	if err := f.ready(); err != nil {
		return err
	}
	return f.conn.Delete(p)
}

func (f *FTP) DeleteDir(p string) error {
	if err := f.ready(); err != nil {
		return err
	}
	return f.conn.RemoveDirRecur(p)
}

func (f *FTP) ListFiles(dir string) ([]string, error) {
	if err := f.ready(); err != nil {
		return nil, err
	}
	return f.conn.NameList(dir)
}

// Mirror mengunggah isi folder lokal ke folder remote.
func (f *FTP) Mirror(localDir, remoteDir string) error {
	entries, err := os.ReadDir(localDir)
	if err != nil {
		return err
	}
	if _, err := f.ListFiles(remoteDir); err != nil {
		if err := f.Mkdir(remoteDir); err != nil {
			return err
		}
	}
	for _, e := range entries {
		l, r := localDir+string(os.PathSeparator)+e.Name(), path.Join(remoteDir, e.Name())
		if e.IsDir() {
			err = f.Mirror(l, r)
		} else {
			err = f.Upload(l, r)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (f *FTP) Close() error {
	if f.conn == nil {
		return nil
	}
	c := f.conn
	f.conn = nil
	return c.Quit()
}
