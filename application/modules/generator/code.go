package generator

import (
	"os"
	"path/filepath"
	"strconv"

	"github.com/godzam/ci3go/application"
	"github.com/godzam/ci3go/application/codegen"
	"github.com/godzam/ci3go/application/modules/crud"
	"github.com/godzam/ci3go/system/core"
)

// CodeDir = folder modul di source code. Penulisan kode hanya jalan bila folder ini ada
// (di mesin pengembang), tidak di server produksi atau image Docker yang hanya berisi binary.
const CodeDir = "application/modules"

func canWriteCode(c *core.Context) bool {
	if c.App.Production {
		return false
	}
	st, err := os.Stat(filepath.Join(CodeDir, "generated.go"))
	return err == nil && !st.IsDir()
}

func writtenCode(mods []crud.CrudModule) map[string]bool {
	out := map[string]bool{}
	for _, m := range mods {
		out[m.Slug] = codegen.Exists(CodeDir, m.Slug)
	}
	return out
}

// generatorCode menulis modul dinamis sebagai kode Go (controller, model, view, RBAC, migrasi, tes).
func generatorCode(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	m := foundModule(c)
	if m == nil {
		return
	}
	fail := func(msg string) {
		c.Session.SetFlashdata("error", msg)
		c.Redirect("admin/generator")
	}
	if !canWriteCode(c) {
		fail("Penulisan kode hanya bisa dari mesin pengembang (bukan produksi, folder " + CodeDir + " harus ada). Di tempat lain pakai: server make:crud " + m.Slug + " --from-db")
		return
	}
	if why := m.Unsupported(); why != "" {
		fail("Modul ini belum bisa dijadikan kode: " + why + ".")
		return
	}
	spec := cloneModule(*m)
	if errs := crud.CheckSpec(c.DB, &spec); len(errs) > 0 {
		fail(errs[0])
		return
	}
	res, err := codegen.Generate(spec, codegen.Options{Dir: CodeDir, Force: true})
	if err == nil {
		err = codegen.Registry(CodeDir)
	}
	if err != nil {
		fail("Gagal menulis kode: " + err.Error())
		return
	}
	application.LogCreate(c, "module_code", m.Slug, m.Title, map[string]any{"files": res.Files})
	c.Session.SetFlashdata("success", "Kode modul "+m.Title+" ditulis ke "+CodeDir+"/"+m.Slug+" ("+strconv.Itoa(len(res.Files))+" berkas). Build ulang (go build) lalu jalankan migrasi; setelah modul Go berjalan, klik \"Lepas definisi\" supaya tidak dobel.")
	c.Redirect("admin/generator")
}

// generatorRelease melepas definisi dinamis (tabel, izin, dan data tetap) setelah kodenya dipakai.
func generatorRelease(c *core.Context) {
	if !application.MustPost(c) {
		return
	}
	m := foundModule(c)
	if m == nil {
		return
	}
	if !codegen.Exists(CodeDir, m.Slug) || !application.HasModule(m.Slug) {
		c.Session.SetFlashdata("error", "Modul Go "+m.Slug+" belum ditulis atau belum ikut ter-build. Tulis kodenya dan jalankan build baru dulu.")
		c.Redirect("admin/generator")
		return
	}
	c.Check(crud.Release(c.DB, m.Slug))
	application.LogDelete(c, "module_definition", m.Slug, m.Title, map[string]any{"table": m.Table, "keep_data": true})
	c.Session.SetFlashdata("success", "Definisi dinamis dilepas. Modul "+m.Title+" sekarang berjalan dari kode Go di admin/"+m.Slug+" (data tetap).")
	c.Redirect("admin/generator")
}
