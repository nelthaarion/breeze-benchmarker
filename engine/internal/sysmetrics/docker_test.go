package sysmetrics

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The isolated/network topology points the Docker CLI at the device under test with DOCKER_HOST
// (often ssh://...). Every Docker operation must go through that CLI; a raw HTTP client dialing
// /var/run/docker.sock would inspect the orchestrator's daemon instead of the DUT's.
func TestRunningUsesTheDockerCLIAndHonorsDockerHost(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "docker-host.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$DOCKER_HOST\" >> \"" + log + "\"\necho true\n"
	bin := filepath.Join(dir, "docker")
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DOCKER_HOST", "ssh://bench@10.0.0.7")

	d := NewDocker("/var/run/docker.sock")
	running, err := d.Running(context.Background(), "bench-framework-go-x")
	if err != nil {
		t.Fatal(err)
	}
	if !running {
		t.Fatal("the fake docker CLI reported running=true")
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "ssh://bench@10.0.0.7") {
		t.Fatalf("the Docker CLI was not given DOCKER_HOST: %q", data)
	}
}

func fakeDocker(t *testing.T, out string) (bin string, log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "args.log")
	bin = filepath.Join(dir, "docker")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"" + log + "\"\nprintf '%s\\n' \"" + out + "\"\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin, log
}

func TestDockerCLIPrefersDockerHostOverTheConfiguredSocket(t *testing.T) {
	_, log := fakeDocker(t, "true")
	t.Setenv("DOCKER_HOST", "ssh://bench@10.0.0.7")
	d := NewDocker("/tmp/custom.sock")
	if _, err := d.Running(context.Background(), "sut"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "/tmp/custom.sock") {
		t.Fatalf("DOCKER_HOST must win over a custom socket: %s", data)
	}
	if !strings.Contains(string(data), "container inspect") {
		t.Fatalf("the CLI was not called: %s", data)
	}
}

func TestDockerCLIUsesTheConfiguredSocketWhenDockerHostIsUnset(t *testing.T) {
	_, log := fakeDocker(t, "true")
	t.Setenv("DOCKER_HOST", "")
	d := NewDocker("/tmp/custom.sock")
	if _, err := d.Running(context.Background(), "sut"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "-H unix:///tmp/custom.sock") {
		t.Fatalf("the custom socket was not passed to the CLI: %s", data)
	}
}
