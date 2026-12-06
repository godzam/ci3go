package main

import (
	"html/template"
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
	for src, want := range map[string]string{
		`<?php foreach ($a as $k => $v): ?><?= e($k) ?>=<?= e($v) ?><?php endforeach ?><?= e($v) ?>`: `{{range $k, $v := $.a}}{{$k}}={{$v}}{{end}}{{$.v}}`,
		`<?php if (!empty($x)): ?>a<?php elseif ($y): ?>b<?php else: ?>c<?php endif ?>`:              `{{if $.x}}a{{else if $.y}}b{{else}}c{{end}}`,
		`<?php if ($x) { ?>a<?php } else { ?>b<?php } ?><script>x={{y}}</script>`:                    `{{if $.x}}a{{else}}b{{end}}<script>x={{"{{"}}y}}</script>`,
	} {
		got, n := ConvertView(src)
		if got != want || n != 0 || Valid(got) != nil {
			t.Errorf("%d %q %v", n, got, Valid(got))
		}
	}
	// blok yang tidak dipahami disembunyikan, bukan dibuka untuk semua orang
	guard, n := ConvertView(`<?php if (can('users.delete')): ?>HAPUS<?php else: ?>-<?php endif ?><?php foreach (x() as $r): ?>y`)
	var shown strings.Builder
	tpl := template.Must(template.New("v").Parse(guard))
	if err := tpl.Execute(&shown, nil); err != nil || n != 2 || shown.String() != "-" {
		t.Fatalf("%d %q %q %v", n, guard, shown.String(), err)
	}
}
