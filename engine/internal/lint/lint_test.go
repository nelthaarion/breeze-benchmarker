package lint

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"benchplatform/internal/config"
)

var kit = &config.Kit{
	AllowedFiles:    []string{"*.go", "go.mod", "benchmark.yaml"},
	ReservedFiles:   []string{"zz_*.go"},
	SourceGlobs:     []string{"*.go"},
	RequiredFiles:   []string{"benchmark.yaml"},
	RequiredSymbols: []string{`func main\(`},
	MaxFiles:        5, MaxFileBytes: 2000, MaxTotalBytes: 5000,
	Forbidden:   []config.Rule{{Pattern: `"os/exec"`, Message: "no processes"}, {Pattern: `(?i)\b(?:zrk|wrk2?)\b`, Message: "references the load generator"}},
	FileRules:   []config.FileRule{{File: "go.mod", Pattern: `(?m)^module bench\s*$`, Message: "module must be bench"}},
	EnvPatterns: []string{`os\.Getenv\("([A-Za-z0-9_]+)"\)`},
	DynamicEnv:  []string{`os\.Getenv\([^")]`},
	AllowedEnv:  []string{"PORT"},
}

func put(t *testing.T, files map[string]string) string {
	dir := t.TempDir()
	for n, c := range files {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const good = "package main\nfunc main() { _ = os.Getenv(\"PORT\") }\n"

func violations(t *testing.T, files map[string]string) string {
	r := Check(kit, put(t, files))
	if r.OK != (len(r.Violations) == 0) {
		t.Fatalf("OK flag inconsistent: %+v", r)
	}
	return strings.Join(r.Violations, "\n")
}

func TestCleanImplementationPasses(t *testing.T) {
	if v := violations(t, map[string]string{"main.go": good, "benchmark.yaml": "name: x\n", "go.mod": "module bench\n"}); v != "" {
		t.Fatalf("unexpected violations:\n%s", v)
	}
}

func TestRulesCatchCheats(t *testing.T) {
	cases := map[string]struct {
		files map[string]string
		want  string
	}{
		"subdir":       {map[string]string{"main.go": good, "benchmark.yaml": "n"}, ""},
		"reserved":     {map[string]string{"main.go": good, "benchmark.yaml": "n", "zz_benchstats.go": "package main"}, "reserved"},
		"dockerfile":   {map[string]string{"main.go": good, "benchmark.yaml": "n", "Dockerfile": "FROM x"}, "file type not allowed"},
		"forbidden":    {map[string]string{"main.go": good + "import \"os/exec\"\n", "benchmark.yaml": "n"}, "no processes"},
		"load gen":     {map[string]string{"main.go": good + "// if ua == \"zrk\" {}\n", "benchmark.yaml": "n"}, "load generator"},
		"env":          {map[string]string{"main.go": good + "var _ = os.Getenv(\"BENCH_MODE\")\n", "benchmark.yaml": "n"}, "BENCH_MODE"},
		"dynamic env":  {map[string]string{"main.go": good + "var _ = os.Getenv(name)\n", "benchmark.yaml": "n"}, "dynamic environment"},
		"binary":       {map[string]string{"main.go": good + "\x00", "benchmark.yaml": "n"}, "binary"},
		"too big":      {map[string]string{"main.go": good + strings.Repeat("//x\n", 1000), "benchmark.yaml": "n"}, "byte limit"},
		"missing main": {map[string]string{"main.go": "package main\n", "benchmark.yaml": "n"}, "required pattern"},
		"missing yaml": {map[string]string{"main.go": good}, "benchmark.yaml: required file"},
		"wrong module": {map[string]string{"main.go": good, "benchmark.yaml": "n", "go.mod": "module evil\n"}, "module must be bench"},
		"too many":     {map[string]string{"main.go": good, "benchmark.yaml": "n", "a.go": "p", "b.go": "p", "c.go": "p", "d.go": "p"}, "exceed the limit"},
	}
	for name, c := range cases {
		if name == "subdir" {
			dir := put(t, c.files)
			_ = os.Mkdir(filepath.Join(dir, "pkg"), 0o755)
			if r := Check(kit, dir); r.OK || !strings.Contains(strings.Join(r.Violations, ";"), "sub-directories") {
				t.Errorf("subdir not caught: %+v", r)
			}
			continue
		}
		if v := violations(t, c.files); !strings.Contains(v, c.want) {
			t.Errorf("%s: want violation containing %q, got:\n%s", name, c.want, v)
		}
	}
}

func TestSymlinkRejected(t *testing.T) {
	dir := put(t, map[string]string{"main.go": good, "benchmark.yaml": "n"})
	if err := os.Symlink("/etc/passwd", filepath.Join(dir, "link.go")); err != nil {
		t.Skip("symlinks unavailable")
	}
	if r := Check(kit, dir); r.OK {
		t.Fatal("symlink must be rejected")
	}
}
