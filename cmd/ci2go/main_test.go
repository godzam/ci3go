package main

import (
	"strings"
	"testing"
)

func TestConvertView(t *testing.T) {
	src := `<?php defined('BASEPATH') OR exit('No direct script access allowed') ?>
<?php foreach ($items as $item): ?><li><?php echo htmlspecialchars($item) ?> <?= e($item->name) ?> <?= e($title) ?></li><?php endforeach ?>`
	out, todo := ConvertView(src)
	want := `{{range $item := $.items}}<li>{{$item}} {{index $item "name"}} {{$.title}}</li>{{end}}`
	if todo != 0 || strings.TrimSpace(out) != want || Valid(out) != nil {
		t.Fatalf("%d %q %v", todo, out, Valid(out))
	}
	bad, n := ConvertView(`<?php foreach ($a as $k => $v): ?>x<?php endforeach ?>`)
	if n != 1 || Valid(bad) == nil {
		t.Fatal("view rusak harus terdeteksi", bad)
	}
}
