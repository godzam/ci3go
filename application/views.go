package application

import (
	"embed"
	"io/fs"
)

// Layout dan halaman error ikut terkompilasi ke biner; view tiap modul
// tertanam di package modulnya. Salin file ke application/views/<modul>/ untuk menimpanya.
//
//go:embed views
var viewFS embed.FS

func kernelViews() fs.FS {
	sub, err := fs.Sub(viewFS, "views")
	if err != nil {
		panic(err)
	}
	return sub
}

// ViewsOf mengambil folder views/ dari go:embed sebuah modul.
func ViewsOf(f fs.FS) fs.FS {
	sub, err := fs.Sub(f, "views")
	if err != nil {
		panic(err)
	}
	return sub
}
