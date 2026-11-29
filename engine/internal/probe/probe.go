// Package probe verifies, from the outside, that a running implementation really behaves like the
// contract says. It sends randomised requests and checks every answer, and it does so with raw
// HTTP/1.1 requests whose header set is identical to Zrk's (Host + custom headers only: no
// User-Agent, no Accept), so the system under test cannot tell probes from benchmark traffic.
package probe

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"benchplatform/internal/model"
	"benchplatform/internal/spec"
)

// Client is a single keep-alive HTTP/1.1 connection.
type Client struct {
	Addr    string // host:port
	Timeout time.Duration
	conn    net.Conn
	br      *bufio.Reader
}

func New(addr string) *Client { return &Client{Addr: addr, Timeout: 10 * time.Second} }

func (c *Client) Close() { c.reset() }

func (c *Client) reset() {
	if c.conn != nil {
		_ = c.conn.Close()
	}
	c.conn, c.br = nil, nil
}

func encode(rq spec.Request, host string) []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s %s HTTP/1.1\r\nHost: %s\r\n", rq.Method, rq.Path, host)
	for k, vs := range rq.Header {
		for _, v := range vs {
			fmt.Fprintf(&b, "%s: %s\r\n", k, v)
		}
	}
	if len(rq.Body) > 0 {
		fmt.Fprintf(&b, "Content-Length: %d\r\n", len(rq.Body))
	}
	b.WriteString("\r\n")
	b.Write(rq.Body)
	return b.Bytes()
}

// Do sends one request and reads the complete response. A stale keep-alive connection is
// retried once, but only if nothing was received (so a non-idempotent request is never replayed
// after the server may have processed it).
func (c *Client) Do(rq spec.Request) (spec.Response, error) {
	for attempt := 0; attempt < 2; attempt++ {
		reused := c.conn != nil
		if c.conn == nil {
			conn, err := net.DialTimeout("tcp", c.Addr, 5*time.Second)
			if err != nil {
				return spec.Response{}, err
			}
			c.conn, c.br = conn, bufio.NewReader(conn)
		}
		_ = c.conn.SetDeadline(time.Now().Add(c.Timeout))
		if _, err := c.conn.Write(encode(rq, c.Addr)); err != nil {
			c.reset()
			if reused && attempt == 0 {
				continue
			}
			return spec.Response{}, err
		}
		resp, err := http.ReadResponse(c.br, &http.Request{Method: rq.Method})
		if err != nil {
			c.reset()
			if reused && attempt == 0 && (errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)) {
				continue
			}
			return spec.Response{}, err
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
		_ = resp.Body.Close()
		if err != nil {
			c.reset()
			return spec.Response{}, err
		}
		if resp.Close {
			c.reset()
		}
		return spec.Response{Status: resp.StatusCode, Header: resp.Header, Body: body}, nil
	}
	return spec.Response{}, errors.New("connection failed")
}

// Conform sends n randomised cases of one endpoint and checks every answer.
func Conform(c *Client, ep spec.Endpoint, g *spec.Gen, n int) model.Conformance {
	res := model.Conformance{Cases: n}
	for i := 0; i < n; i++ {
		cs := ep.New(g)
		resp, err := c.Do(cs.Req)
		if err == nil {
			err = cs.Check(resp)
		}
		if err != nil {
			res.Failures++
			if len(res.Examples) < 3 {
				res.Examples = append(res.Examples, fmt.Sprintf("%s %s: %v", cs.Req.Method, cs.Req.Path, err))
			}
		}
	}
	res.OK = res.Failures == 0
	return res
}

// UnknownRoutes checks that the application serves only the contract's routes: random paths,
// the other suite's routes, conventional extras (/health, /metrics, ...) and wrong methods must
// all be answered with 404 or 405. A catch-all handler that returns canned data fails here.
func UnknownRoutes(c *Client, suite string, g *spec.Gen) model.Check {
	type probeReq struct{ method, path string }
	var reqs []probeReq
	reqs = append(reqs, probeReq{"GET", "/" + g.Str(12, 20)}, probeReq{"GET", "/" + g.Str(6, 10) + "/" + g.Str(6, 10)},
		probeReq{"GET", "/"}, probeReq{"GET", "/health"}, probeReq{"GET", "/healthz"}, probeReq{"GET", "/metrics"},
		probeReq{"GET", "/__bench/stats"}, probeReq{"GET", "/__bench/info"})
	allowed := map[string]map[string]bool{} // path -> methods that exist
	for _, ep := range spec.Catalog() {
		path := strings.Replace(ep.Path, ":id", "1", 1)
		if ep.Suite != suite {
			reqs = append(reqs, probeReq{ep.Method, path}) // belongs to the other suite: must not exist here
			continue
		}
		if allowed[path] == nil {
			allowed[path] = map[string]bool{}
		}
		allowed[path][ep.Method] = true
	}
	for path, methods := range allowed {
		for _, m := range []string{"DELETE", "PUT", "PATCH"} {
			if !methods[m] {
				reqs = append(reqs, probeReq{m, path})
				break
			}
		}
	}
	var bad []string
	for _, r := range reqs {
		resp, err := c.Do(spec.Request{Method: r.method, Path: r.path})
		switch {
		case err != nil:
			bad = append(bad, fmt.Sprintf("%s %s: %v", r.method, r.path, err))
		case resp.Status != 404 && resp.Status != 405:
			bad = append(bad, fmt.Sprintf("%s %s answered %d (must be 404 or 405)", r.method, r.path, resp.Status))
		}
	}
	if len(bad) > 0 {
		if len(bad) > 4 {
			bad = append(bad[:4], fmt.Sprintf("... and %d more", len(bad)-4))
		}
		return model.Check{OK: false, Detail: strings.Join(bad, "; ")}
	}
	return model.Check{OK: true, Detail: fmt.Sprintf("%d probes answered 404/405", len(reqs))}
}

// RunLoop sends one randomised, checked request per tick (rate per second) until ctx ends. It
// runs next to the benchmark traffic to catch implementations that answer correctly only when
// nobody is looking. Wrong answers count as Failed; connection problems under overload are
// counted separately and do not invalidate a result.
func RunLoop(ctx context.Context, addr string, ep spec.Endpoint, g *spec.Gen, rate int) (model.ProbeStats, []time.Time) {
	var st model.ProbeStats
	var sent []time.Time
	if rate <= 0 {
		return st, sent
	}
	c := New(addr)
	defer c.Close()
	t := time.NewTicker(time.Second / time.Duration(rate))
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return st, sent
		case <-t.C:
		}
		cs := ep.New(g)
		at := time.Now()
		resp, err := c.Do(cs.Req)
		if ctx.Err() != nil {
			return st, sent
		}
		sent = append(sent, at)
		st.Total++
		if err != nil {
			st.TransportErrors++
			continue
		}
		if err := cs.Check(resp); err != nil {
			st.Failed++
			if len(st.Examples) < 3 {
				st.Examples = append(st.Examples, fmt.Sprintf("%s %s: %v", cs.Req.Method, cs.Req.Path, err))
			}
		}
	}
}
