package stage

import (
	"os"
	"path/filepath"
	"testing"

	"benchplatform/internal/config"
)

func write(t *testing.T, p, c string) {
	t.Helper()
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T, kind string) *config.Implementation {
	root := t.TempDir()
	kitDir := filepath.Join(root, "go", "_platform")
	write(t, filepath.Join(kitDir, "Dockerfile"), "FROM scratch\n")
	write(t, filepath.Join(kitDir, "language.yaml"), "id: go\n")
	write(t, filepath.Join(kitDir, "harness", "h.go"), "package harness\n")
	impl := filepath.Join(root, "go", "gin")
	write(t, filepath.Join(impl, "main.go"), "package main\n")
	write(t, filepath.Join(impl, "benchmark.yaml"), "name: Gin\n")
	write(t, filepath.Join(impl, "Dockerfile"), "FROM evil\n") // contributor Dockerfile must never reach the build
	return &config.Implementation{Kind: kind, Language: "go", Dir: "gin", ID: "go-gin", Path: impl,
		Kit: &config.Kit{Dir: kitDir, Dockerfile: "Dockerfile", AllowedFiles: []string{"*.go", "benchmark.yaml"}}}
}

func TestStageUsesPlatformDockerfileOnly(t *testing.T) {
	impl := fixture(t, config.KindFramework)
	s, err := Stage(impl, "")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(s.Dir)
	b, _ := os.ReadFile(s.Dockerfile)
	if string(b) != "FROM scratch\n" {
		t.Fatalf("Dockerfile must come from the kit, got %q", b)
	}
	for _, want := range []string{"app/main.go", "app/benchmark.yaml", "platform/harness/h.go"} {
		if _, err := os.Stat(filepath.Join(s.Dir, want)); err != nil {
			t.Errorf("%s missing: %v", want, err)
		}
	}
	for _, bad := range []string{"app/Dockerfile", "platform/language.yaml", "queries.json"} {
		if _, err := os.Stat(filepath.Join(s.Dir, bad)); err == nil {
			t.Errorf("%s must not be staged", bad)
		}
	}
}

func TestSourceHashTracksContent(t *testing.T) {
	impl := fixture(t, config.KindFramework)
	a, _ := Stage(impl, "")
	b, _ := Stage(impl, "")
	defer os.RemoveAll(a.Dir)
	defer os.RemoveAll(b.Dir)
	if a.SourceSHA256 != b.SourceSHA256 || len(a.SourceSHA256) != 64 {
		t.Fatal("hash must be stable")
	}
	write(t, filepath.Join(impl.Path, "main.go"), "package main // changed\n")
	c, _ := Stage(impl, "")
	defer os.RemoveAll(c.Dir)
	if c.SourceSHA256 == a.SourceSHA256 {
		t.Fatal("hash must change with the source")
	}
}

func TestORMStagingWritesQueriesJSON(t *testing.T) {
	impl := fixture(t, config.KindORM)
	q := filepath.Join(t.TempDir(), "queries.yaml")
	write(t, q, "version: 1\nendpoints:\n  orm_single:\n    - {name: user, sql: 'SELECT 1', calls: 1, rows: 1}\n")
	s, err := Stage(impl, q)
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(s.Dir)
	js, err := os.ReadFile(filepath.Join(s.Dir, "queries.json"))
	if err != nil || len(js) < 20 {
		t.Fatalf("queries.json: %v %q", err, js)
	}
}

func TestDocumentationDoesNotChangeTheFingerprintInput(t *testing.T) {
	impl := fixture(t, config.KindFramework)
	impl.Kit.AllowedFiles = append(impl.Kit.AllowedFiles, "README.md")
	write(t, filepath.Join(impl.Path, "README.md"), "first\n")
	a, err := Stage(impl, "")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(a.Dir)
	write(t, filepath.Join(impl.Path, "README.md"), "second, corrected typo\n")
	b, _ := Stage(impl, "")
	defer os.RemoveAll(b.Dir)
	if a.SourceSHA256 == b.SourceSHA256 {
		t.Fatal("the provenance digest covers every contributed file, documentation included")
	}
	if a.CodeSHA256 != b.CodeSHA256 {
		t.Fatal("editing a README must not make a stored measurement stale")
	}
	write(t, filepath.Join(impl.Path, "main.go"), "package main // behaviour changed\n")
	c, _ := Stage(impl, "")
	defer os.RemoveAll(c.Dir)
	if c.CodeSHA256 == b.CodeSHA256 {
		t.Fatal("code changes must be detected")
	}
}

func TestKitAndTreeHashes(t *testing.T) {
	impl := fixture(t, config.KindFramework)
	a, _ := Stage(impl, "")
	defer os.RemoveAll(a.Dir)
	if len(a.KitSHA256) != 64 {
		t.Fatalf("kit hash: %q", a.KitSHA256)
	}
	write(t, filepath.Join(impl.Kit.Dir, "Dockerfile"), "FROM scratch\nRUN echo tuned\n")
	b, _ := Stage(impl, "")
	defer os.RemoveAll(b.Dir)
	if a.KitSHA256 == b.KitSHA256 {
		t.Fatal("a changed platform kit must invalidate stored results")
	}
	if HashTree(filepath.Join(t.TempDir(), "missing")) != HashTree(t.TempDir()) {
		t.Fatal("a missing directory hashes like an empty one")
	}
}
