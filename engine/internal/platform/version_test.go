package platform

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestZrkDockerPinMatchesRuntimeRequirement(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate source")
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(file), "../../Dockerfile"))
	if err != nil {
		t.Fatal(err)
	}
	want := "ARG ZRK_REF=v" + RequiredZrkVersion + "\n"
	if !strings.Contains(string(data), want) {
		t.Fatalf("Docker Zrk pin must match runtime requirement %s", RequiredZrkVersion)
	}
}
