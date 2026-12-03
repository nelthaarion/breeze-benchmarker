package dut

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"benchplatform/internal/energy"
	"benchplatform/internal/sysmetrics"
)

// Remote reads a DUT through the agent running on it. This is the isolated topology: the
// orchestrator and Zrk are on one machine, Remote points at the other.
type Remote struct {
	BaseURL string
	Token   string
	HC      *http.Client

	// A remote agent endpoint does not itself prove a different physical machine. This flag is an
	// operator attestation; a shared kernel boot ID is still rejected automatically.
	confirmPhysicalIsolation bool

	once sync.Once
	info HostInfo
	err  error
}

// NewRemote builds a client for an agent. The URL is the agent's base address, e.g. http://dut:8100.
// The physical-isolation attestation is read from BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION, which keeps
// the CLI behaviour unchanged. The network coordinator uses NewRemoteWithIsolation instead so it can
// pass the attestation that came with the DUT registration.
func NewRemote(base, token string) (*Remote, error) {
	return NewRemoteWithIsolation(base, token, os.Getenv("BENCH_CONFIRM_PHYSICAL_DUT_ISOLATION") == "1")
}

// NewRemoteWithIsolation is NewRemote with an explicit operator attestation. confirm says the
// operator has verified that the agent runs on a separate physical machine; a shared kernel boot ID
// is still rejected automatically, so the attestation can only upgrade a genuinely different boot.
func NewRemoteWithIsolation(base, token string, confirm bool) (*Remote, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid DUT agent URL %q: it must look like http://dut-host:8100", base)
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("the DUT agent needs a token (BENCH_DUT_AGENT_TOKEN)")
	}
	return &Remote{BaseURL: u.String(), Token: token,
		HC:                       &http.Client{Timeout: 10 * time.Second},
		confirmPhysicalIsolation: confirm}, nil
}

func (r *Remote) Isolated() bool {
	if !r.confirmPhysicalIsolation || r.info.KernelBootID == "" {
		return false
	}
	localBootID := sysmetrics.KernelBootID()
	return localBootID != "" && localBootID != r.info.KernelBootID
}

func (r *Remote) Describe() string {
	host := r.info.Host
	if host == "" {
		host = "not yet identified"
	}
	return fmt.Sprintf("remote DUT agent %s (host %s)", r.BaseURL, host)
}

func (r *Remote) Close() error {
	r.HC.CloseIdleConnections()
	return nil
}

func (r *Remote) get(ctx context.Context, path string, q url.Values, out any) error {
	u := r.BaseURL + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+r.Token)
	resp, err := r.HC.Do(req)
	if err != nil {
		return fmt.Errorf("DUT agent %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("DUT agent %s: status %d: %s", u, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (r *Remote) Host(ctx context.Context) (HostInfo, error) {
	r.once.Do(func() {
		var info HostInfo
		if err := r.get(ctx, "/v1/host", nil, &info); err != nil {
			r.err = err
			return
		}
		switch {
		case info.APIVersion != APIVersion:
			r.err = fmt.Errorf("DUT agent speaks protocol v%d, this engine speaks v%d: upgrade both to the same build", info.APIVersion, APIVersion)
		case info.Methodology != energy.Name:
			r.err = fmt.Errorf("DUT agent uses energy methodology %q, this engine uses %q: results would not be comparable", info.Methodology, energy.Name)
		default:
			r.info = info
		}
	})
	return r.info, r.err
}

func (r *Remote) Sample(ctx context.Context, t Targets) (Sample, error) {
	q := url.Values{}
	if t.SUT != "" {
		q.Set("sut", t.SUT)
	}
	if t.DB != "" {
		q.Set("db", t.DB)
	}
	var s Sample
	// T1/T4 are on the orchestrator clock; the agent supplies T2/T3 on the DUT clock. The NTP
	// offset estimate maps the DUT wall timestamp into the orchestrator's clock domain.
	t1 := time.Now()
	if err := r.get(ctx, "/v1/sample", q, &s); err != nil {
		return Sample{}, err
	}
	t4 := time.Now()
	if err := alignRemoteSample(&s, t1, t4); err != nil {
		return Sample{}, err
	}
	return s, nil
}

// alignRemoteSample applies the NTP four-timestamp offset estimate. networkRTT excludes the
// agent's measured processing time, so half of it is a conservative synchronization uncertainty
// under the usual symmetric-path assumption. Large or malformed exchanges are rejected.
func alignRemoteSample(s *Sample, t1, t4 time.Time) error {
	if s.AgentRecvWall.IsZero() || s.AgentSendWall.IsZero() || s.Wall.IsZero() {
		return fmt.Errorf("DUT agent did not return clock-sync timestamps; upgrade the agent and orchestrator together")
	}
	serverWork := s.AgentSendWall.Sub(s.AgentRecvWall)
	networkRTT := t4.Sub(t1) - serverWork
	if serverWork < 0 || networkRTT < 0 {
		return fmt.Errorf("DUT agent returned invalid clock-sync timestamps")
	}
	offset := (s.AgentRecvWall.Sub(t1) + s.AgentSendWall.Sub(t4)) / 2 // DUT clock minus orchestrator clock
	uncertainty := networkRTT/2 + time.Millisecond                    // include timestamping/scheduling margin
	if uncertainty > MaxClockUncertainty {
		return fmt.Errorf("DUT clock alignment uncertainty %s exceeds limit %s (network RTT %s)",
			uncertainty, MaxClockUncertainty, networkRTT)
	}
	s.ClockOffsetNS = int64(offset)
	s.ClockUncertaintyNS = int64(uncertainty)
	s.Wall = s.Wall.Add(-offset) // now comparable with t0/t1 from the load generator
	return nil
}
