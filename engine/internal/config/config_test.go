package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const kitYAML = `
id: go
name: Go
allowed_files: ["*.go", "benchmark.yaml"]
forbidden:
  - {pattern: 'os/exec', message: no processes}
`

func mk(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tree(t *testing.T) (fw, orm string) {
	root := t.TempDir()
	fw, orm = filepath.Join(root, "frameworks"), filepath.Join(root, "orms")
	for _, base := range []string{fw, orm} {
		mk(t, filepath.Join(base, "go", "_platform", "language.yaml"), kitYAML)
		mk(t, filepath.Join(base, "go", "_platform", "Dockerfile"), "FROM scratch\n")
	}
	return
}

func TestDiscoveryLanguageThenImplementation(t *testing.T) {
	fw, orm := tree(t)
	mk(t, filepath.Join(fw, "go", "gin", "benchmark.yaml"), "name: Gin\nversion: '1.x'\n")
	mk(t, filepath.Join(fw, "go", "nethttp", "benchmark.yaml"), "name: net/http\n")
	mk(t, filepath.Join(orm, "go", "gorm", "benchmark.yaml"), "name: GORM\nraw_sql: [orm_complex]\n")
	mk(t, filepath.Join(fw, "go", "_template", "benchmark.yaml"), "name: ignored\n") // reserved

	reg := NewRegistry(fw, orm)
	if err := reg.Scan(); err != nil {
		t.Fatal(err)
	}
	ids := func(kind string) string {
		var s []string
		for _, i := range reg.List(kind) {
			s = append(s, i.ID)
		}
		return strings.Join(s, ",")
	}
	if ids(KindFramework) != "go-gin,go-nethttp" || ids(KindORM) != "go-gorm" {
		t.Fatalf("frameworks=%s orms=%s invalid=%+v", ids(KindFramework), ids(KindORM), reg.Invalid())
	}
	g, _ := reg.Get(KindORM, "go-gorm")
	if g.Language != "go" || g.Manifest.RawSQL[0] != "orm_complex" || g.Manifest.Version != "n/a" {
		t.Fatalf("%+v", g)
	}
	// a new directory is discovered on the next scan, with no code change
	mk(t, filepath.Join(fw, "go", "fiber", "benchmark.yaml"), "name: Fiber\n")
	_ = reg.Scan()
	if _, ok := reg.Get(KindFramework, "go-fiber"); !ok {
		t.Fatal("go-fiber not discovered")
	}
	if got := reg.Languages(KindFramework); len(got) != 1 || got[0] != "go" {
		t.Fatalf("languages = %v", got)
	}
}

func TestInvalidInputsAreReportedNotFatal(t *testing.T) {
	fw, orm := tree(t)
	mk(t, filepath.Join(fw, "go", "ok", "benchmark.yaml"), "name: OK\n")
	mk(t, filepath.Join(fw, "go", "typo", "benchmark.yaml"), "name: T\nbogus: 1\n")
	mk(t, filepath.Join(fw, "go", "noname", "benchmark.yaml"), "version: '1'\n")
	mk(t, filepath.Join(fw, "go", "rawfw", "benchmark.yaml"), "name: R\nraw_sql: [orm_single]\n")
	mk(t, filepath.Join(fw, "go", "BadName", "benchmark.yaml"), "name: B\n")
	mk(t, filepath.Join(orm, "go", "badraw", "benchmark.yaml"), "name: B\nraw_sql: [plaintext]\n")
	mk(t, filepath.Join(fw, "go", "empty", "x.txt"), "no manifest")
	mk(t, filepath.Join(fw, "rust", "_platform", "language.yaml"), "id: wrong\nallowed_files: ['*.rs']\n") // bad kit
	reg := NewRegistry(fw, orm)
	_ = reg.Scan()
	if len(reg.List(KindFramework)) != 1 || reg.List(KindFramework)[0].ID != "go-ok" {
		t.Fatalf("only go-ok should be valid: %+v", reg.List(KindFramework))
	}
	if len(reg.List(KindORM)) != 0 {
		t.Fatal("badraw must be rejected")
	}
	if n := len(reg.Invalid()); n != 7 {
		t.Fatalf("expected 7 invalid entries, got %d: %+v", n, reg.Invalid())
	}
}

func TestKitValidation(t *testing.T) {
	root := t.TempDir()
	lang := filepath.Join(root, "go")
	mk(t, filepath.Join(lang, "_platform", "language.yaml"), kitYAML+"  - {pattern: '([', message: broken}\n")
	mk(t, filepath.Join(lang, "_platform", "Dockerfile"), "FROM scratch\n")
	if _, err := LoadKit(lang); err == nil || !strings.Contains(err.Error(), "bad regex") {
		t.Fatalf("invalid regex must be rejected, got %v", err)
	}
	if _, err := LoadKit(filepath.Join(root, "missing")); err == nil {
		t.Fatal("missing kit must be an error")
	}
}

func TestDisabledSiblingSuppressesStaleActiveCopy(t *testing.T) {
	fw, orm := tree(t)
	mk(t, filepath.Join(fw, "go", "legacy", "benchmark.yaml"), "name: Legacy\n")
	mk(t, filepath.Join(fw, "go", "_disabled-legacy", "DISABLED.md"), "Disabled by maintainers\n")
	mk(t, filepath.Join(fw, "go", "current", "benchmark.yaml"), "name: Current\n")
	reg := NewRegistry(fw, orm)
	if err := reg.Scan(); err != nil {
		t.Fatal(err)
	}
	if got := reg.List(KindFramework); len(got) != 1 || got[0].ID != "go-current" {
		t.Fatalf("expected only the current adapter, got %v", got)
	}
}
