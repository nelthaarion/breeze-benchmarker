// Package sysmetrics collects resource usage of the system under test (SUT) from outside the
// load generator: container CPU/memory via the Docker Engine API (cgroup counters) and host
// energy via RAPL.
package sysmetrics

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"sort"
	"strings"
	"time"
)

const label = "benchplatform.sut=1"

type Docker struct {
	hc                            *http.Client
	Network, CPUs, Memory, CPUSet string
	// PublishBind is the interface the SUT's ports are published on. It is only set in the isolated
	// topology, where the orchestrator lives on another machine and cannot resolve the container
	// name on the device under test's network. Empty means nothing is published, which keeps the
	// same-host sandbox exactly as it was: the SUT is reachable only from the internal network.
	PublishBind string
}

func NewDocker(sock string) *Docker {
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", sock)
	}}
	return &Docker{hc: &http.Client{Transport: tr, Timeout: 10 * time.Second}}
}

type ContainerStat struct {
	At       time.Time
	CPUNanos uint64 // cumulative CPU time consumed by the container's cgroup
	MemBytes uint64 // working set: usage minus inactive file cache (same definition as `docker stats`)
}

// Stat reads one cgroup snapshot. one-shot avoids the daemon's 1 s sampling delay.
func (d *Docker) Stat(ctx context.Context, name string) (ContainerStat, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/containers/"+name+"/stats?stream=false&one-shot=true", nil)
	if err != nil {
		return ContainerStat{}, err
	}
	resp, err := d.hc.Do(req)
	if err != nil {
		return ContainerStat{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return ContainerStat{}, fmt.Errorf("docker stats %s: %s", resp.Status, bytes.TrimSpace(b))
	}
	var raw struct {
		CPU struct {
			Usage struct {
				Total uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
		} `json:"cpu_stats"`
		Mem struct {
			Usage uint64            `json:"usage"`
			Stats map[string]uint64 `json:"stats"`
		} `json:"memory_stats"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		return ContainerStat{}, err
	}
	mem := raw.Mem.Usage
	inactive := raw.Mem.Stats["inactive_file"]             // cgroup v2
	if v, ok := raw.Mem.Stats["total_inactive_file"]; ok { // cgroup v1
		inactive = v
	}
	if inactive < mem {
		mem -= inactive
	}
	return ContainerStat{At: time.Now(), CPUNanos: raw.CPU.Usage.Total, MemBytes: mem}, nil
}

func (d *Docker) Running(ctx context.Context, name string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://docker/containers/"+name+"/json", nil)
	if err != nil {
		return false, err
	}
	resp, err := d.hc.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return false, nil
	}
	var v struct {
		State struct {
			Running bool `json:"Running"`
		} `json:"State"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		return false, err
	}
	return v.State.Running, nil
}

func (d *Docker) cli(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "docker", args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Run(); err != nil {
		s := out.String()
		if args[0] == "build" {
			// Keep the beginning as well as the end: BuildKit repeats the Dockerfile
			// step at the end, often after the compiler's actual error.
			const limit = 128 << 10
			if len(s) > limit {
				s = s[:limit/2] + "\n… middle of Docker build output omitted …\n" + s[len(s)-limit/2:]
			}
		} else if len(s) > 3000 {
			s = "…" + s[len(s)-3000:]
		}
		return out.String(), fmt.Errorf("docker %s: %w\n%s", args[0], err, s)
	}
	return out.String(), nil
}

func (d *Docker) Build(ctx context.Context, tag, contextDir, dockerfile string) error {
	_, err := d.cli(ctx, "build", "--progress=plain", "-t", tag, "-f", dockerfile, contextDir)
	return err
}

func (d *Docker) Pull(ctx context.Context, image string) error {
	_, err := d.cli(ctx, "pull", image)
	return err
}

// ImageID returns "" when the image does not exist locally.
func (d *Docker) ImageID(ctx context.Context, ref string) string {
	out, err := d.cli(ctx, "image", "inspect", "--format", "{{.Id}}", ref)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

// Run starts the system under test. Every SUT gets identical CPU/memory limits and the same
// sandbox: no internet (the network is internal), read-only root filesystem, no capabilities, no
// privilege escalation, bounded processes. The image's own ENTRYPOINT comes from the platform kit.
func (d *Docker) Run(ctx context.Context, name, image string, env map[string]string) error {
	args := []string{"run", "-d", "--name", name, "--label", label, "--network", d.Network,
		"--ulimit", "nofile=1048576:1048576", "--read-only", "--tmpfs", "/tmp:rw,nosuid,size=64m",
		"--cap-drop", "ALL", "--security-opt", "no-new-privileges:true", "--pids-limit", "2048",
		"--sysctl", "net.core.somaxconn=4096"}
	if d.CPUs != "" {
		args = append(args, "--cpus", d.CPUs)
	}
	if d.Memory != "" {
		args = append(args, "--memory", d.Memory, "--memory-swap", d.Memory) // no swap: avoids hidden latency
	}
	if d.CPUSet != "" {
		args = append(args, "--cpuset-cpus", d.CPUSet)
	}
	if d.PublishBind != "" {
		// Only the contract port and the platform's stats port, on one named interface.
		args = append(args, "-p", d.PublishBind+":8080:8080", "-p", d.PublishBind+":9100:9100")
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		args = append(args, "-e", k+"="+env[k])
	}
	_, err := d.cli(ctx, append(args, image)...)
	return err
}

// ReadImageFile returns a small text file from an image without running it (docker create + cp).
func (d *Docker) ReadImageFile(ctx context.Context, image, path string) (string, error) {
	out, err := d.cli(ctx, "create", image)
	if err != nil {
		return "", err
	}
	f := strings.Fields(out)
	if len(f) == 0 {
		return "", fmt.Errorf("docker create returned no container id")
	}
	id := f[len(f)-1]
	defer d.Remove(context.Background(), id)
	cmd := exec.CommandContext(ctx, "docker", "cp", id+":"+path, "-")
	var buf bytes.Buffer
	cmd.Stdout = &buf
	if err := cmd.Run(); err != nil {
		return "", err
	}
	tr := tar.NewReader(&buf)
	if _, err := tr.Next(); err != nil {
		return "", err
	}
	b, err := io.ReadAll(io.LimitReader(tr, 64<<10))
	return strings.TrimSpace(string(b)), err
}

func (d *Docker) Remove(ctx context.Context, name string) {
	_, _ = d.cli(ctx, "rm", "-f", name)
}

func (d *Docker) Logs(ctx context.Context, name string, tail int) string {
	out, _ := d.cli(ctx, "logs", "--tail", fmt.Sprint(tail), name)
	return strings.TrimSpace(out)
}

// SUTs lists benchmark containers on this runner's network, including stopped ones.
func (d *Docker) SUTs(ctx context.Context) ([]string, error) {
	out, err := d.cli(ctx, "ps", "-aq", "--filter", "label="+label, "--filter", "network="+d.Network)
	return strings.Fields(out), err
}

// RemoveSUT blocks until Docker has removed the container and its network endpoint.
// Docker may not have created it at all if startup failed.
func (d *Docker) RemoveSUT(ctx context.Context, name string) error {
	out, err := d.cli(ctx, "container", "inspect", "--format", `{{.Id}} {{index .Config.Labels "benchplatform.sut"}}`, name)
	if err != nil {
		msg := strings.TrimSpace(out)
		if ctx.Err() == nil && (msg == "Error: No such container: "+name || msg == "Error response from daemon: No such container: "+name) {
			return nil
		}
		return err
	}
	fields := strings.Fields(out)
	if len(fields) != 2 || fields[1] != "1" {
		return fmt.Errorf("refusing to remove %s: not a labeled benchmark container", name)
	}
	// Use the immutable ID so a name reused after inspection cannot be removed.
	out, err = d.cli(ctx, "rm", "-f", fields[0])
	if err != nil && ctx.Err() == nil && strings.TrimSpace(out) == "Error response from daemon: No such container: "+fields[0] {
		return nil
	}
	return err
}

// CleanupStale is called only after the runner lock has been acquired.
func (d *Docker) CleanupStale(ctx context.Context) error {
	ids, err := d.SUTs(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := d.RemoveSUT(ctx, id); err != nil {
			return err
		}
	}
	return nil
}

type Info struct {
	NCPU            int    `json:"NCPU"`
	MemTotal        uint64 `json:"MemTotal"`
	OperatingSystem string `json:"OperatingSystem"`
	KernelVersion   string `json:"KernelVersion"`
	Architecture    string `json:"Architecture"`
	ServerVersion   string `json:"ServerVersion"`
	CgroupVersion   string `json:"CgroupVersion"`
}

func (d *Docker) Info(ctx context.Context) (Info, error) {
	out, err := d.cli(ctx, "info", "--format", "{{json .}}")
	if err != nil {
		return Info{}, err
	}
	var i Info
	err = json.Unmarshal([]byte(out), &i)
	return i, err
}

// ContainerID resolves a container name to its full id. The cgroup directory of a container is
// named after the id, not the name, so the agent needs this to find it.
func (d *Docker) ContainerID(ctx context.Context, name string) (string, error) {
	out, err := d.cli(ctx, "container", "inspect", "--format", "{{.Id}}", name)
	if err != nil {
		return "", err
	}
	id := strings.TrimSpace(out)
	if id == "" {
		return "", fmt.Errorf("docker reported no id for container %q", name)
	}
	return id, nil
}

// FindContainer returns the id of the running container of a Compose service ("" if there is none).
func (d *Docker) FindContainer(ctx context.Context, service string) string {
	out, err := d.cli(ctx, "ps", "-q", "--filter", "label=com.docker.compose.service="+service)
	if err != nil {
		return ""
	}
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			return l
		}
	}
	return ""
}
