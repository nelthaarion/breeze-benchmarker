package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
	"benchplatform/internal/sysmetrics"
)

func TestSessionRefusesToStartWhileAnotherSUTRemains(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell Docker stub")
	}
	dir := t.TempDir()
	docker := `#!/bin/sh
case "$1" in
ps) printf '%s\n' leftover-id ;;
*) touch "$UNEXPECTED_DOCKER_CALL"; exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "docker"), []byte(docker), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	unexpected := filepath.Join(dir, "unexpected")
	t.Setenv("UNEXPECTED_DOCKER_CALL", unexpected)
	r := Runner{D: &sysmetrics.Docker{Network: "benchnet"}}
	impl := &config.Implementation{ID: "go-web", Kind: config.KindFramework}
	err := r.withSession(context.Background(), &model.Run{}, impl, nil, "image", func(context.Context, *session) {
		t.Fatal("benchmark started despite previous container")
	})
	if !errors.Is(err, errSUTLifecycle) {
		t.Fatalf("expected lifecycle error, got %v", err)
	}
	if _, err := os.Stat(unexpected); !os.IsNotExist(err) {
		t.Fatalf("unexpected Docker command, stat error: %v", err)
	}
}
