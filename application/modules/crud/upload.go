package crud

import (
	"mime/multipart"
	"path"
	"regexp"

	"github.com/godzam/ci3go/system/libraries"
)

// File unggahan disimpan sebagai uploads/crud/{slug}/{32 hex}.{ext}, sama dengan PHP.
var storedPathRe = regexp.MustCompile(`^crud/[a-z][a-z0-9_]*/[a-f0-9]{32}\.[a-z0-9]{1,10}$`)

func sizeLabel(kb int) string { return libraries.SizeLabel(kb) }

func uploader(root string, f CrudField, slug string) libraries.Uploader {
	u := libraries.Uploader{Root: root, Dir: "crud/" + slug, Label: f.Label, Image: f.Type == "image"}
	if f.Upload != nil {
		u.MaxKB, u.Types, u.MaxWidth, u.Quality = f.Upload.MaxKB, f.Upload.Types, f.Upload.MaxWidth, f.Upload.Quality
	}
	return u
}

func storeUpload(root string, h *multipart.FileHeader, f CrudField, slug string) (string, error) {
	return uploader(root, f, slug).Store(h)
}

// removeUpload hanya menerima path yang mungkin dibuat storeUpload.
func removeUpload(root, rel string) error {
	if !storedPathRe.MatchString(rel) {
		return nil
	}
	return libraries.Uploader{Root: root, Dir: path.Dir(rel)}.Remove(rel)
}
