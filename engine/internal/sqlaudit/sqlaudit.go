// Package sqlaudit proves that every ORM runs the same queries. PostgreSQL itself is the witness:
//
//   - pg_stat_statements (restricted to the unprivileged bench_app role) says which statements the
//     application executed, how often and how many rows they touched;
//   - each statement is reduced to a fingerprint of its *generic query plan* (EXPLAIN GENERIC_PLAN,
//     JSON). Quoting, aliases, qualifiers, parameter numbering and literal-vs-bound parameters do not
//     change the fingerprint; different tables, columns, predicates, ordering, limits or joins do.
//
// The reference fingerprints come from orms/queries.yaml, executed through the same pipeline.
package sqlaudit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"

	"benchplatform/internal/model"
)

type Canon struct {
	Name        string `yaml:"name"`
	SQL         string `yaml:"sql"`
	Calls       int    `yaml:"calls"` // executions per HTTP request
	Rows        int64  `yaml:"rows"`  // rows returned/affected per execution
	Fingerprint string `yaml:"-"`
}

type File struct {
	Version   int                `yaml:"version"`
	Endpoints map[string][]Canon `yaml:"endpoints"`
}

// Load parses orms/queries.yaml.
func Load(path string) (*File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var f File
	if err := yaml.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	for ep, stmts := range f.Endpoints {
		if len(stmts) == 0 {
			return nil, fmt.Errorf("%s: no statements", ep)
		}
		for _, s := range stmts {
			if s.Name == "" || strings.TrimSpace(s.SQL) == "" || s.Calls < 1 {
				return nil, fmt.Errorf("%s: statement needs name, sql and calls >= 1", ep)
			}
		}
	}
	return &f, nil
}

type Stmt struct {
	QueryID string
	Query   string
	Calls   int64
	Rows    int64
}

// Delta is the activity of one statement inside a measurement window.
type Delta struct {
	Query string
	Calls int64
	Rows  int64
}

type DB struct {
	URL     string // superuser connection URL (engine only)
	AppRole string // role the ORM applications use
	mu      sync.Mutex
	fp      map[string]string
}

func New(url, appRole string) *DB { return &DB{URL: url, AppRole: appRole, fp: map[string]string{}} }

func (d *DB) psql(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "psql", append([]string{d.URL, "-X", "-q", "-v", "ON_ERROR_STOP=1"}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("psql: %w: %s", err, strings.TrimSpace(errb.String()))
	}
	return out.Bytes(), nil
}

// CheckServer verifies PostgreSQL >= 16 (EXPLAIN GENERIC_PLAN) and that pg_stat_statements is usable.
func (d *DB) CheckServer(ctx context.Context) error {
	out, err := d.psql(ctx, "-At", "-c", "SHOW server_version_num")
	if err != nil {
		return err
	}
	if v, _ := strconv.Atoi(strings.TrimSpace(string(out))); v < 160000 {
		return fmt.Errorf("PostgreSQL >= 16 required for EXPLAIN GENERIC_PLAN (server_version_num=%s)", strings.TrimSpace(string(out)))
	}
	if _, err := d.psql(ctx, "-At", "-c", "SELECT count(*) FROM pg_stat_statements"); err != nil {
		return fmt.Errorf("pg_stat_statements is not available: %w", err)
	}
	return nil
}

// Snapshot returns cumulative statistics of the statements run by the application role.
func (d *DB) Snapshot(ctx context.Context) ([]Stmt, error) {
	st, _, err := d.SnapshotAt(ctx)
	return st, err
}

// SnapshotAt is Snapshot plus the DATABASE server's clock at the moment it read the counters (clock_timestamp()).
// The runner and PostgreSQL share one kernel clock, so the stamp is exact. Labelling a reading with the time the
// client started the call is off by everything that happens before the server reads: other samples of the same
// tick, process start-up, connecting (0.2-0.5 s under Docker Desktop). A window cut with such labels is shifted
// by that much, which showed up as a steady ~2 % shortfall of statements ("cached or skipped?").
func (d *DB) SnapshotAt(ctx context.Context) ([]Stmt, time.Time, error) {
	q := fmt.Sprintf(`SELECT 'T', extract(epoch FROM clock_timestamp())::text, '', '', ''
UNION ALL
SELECT 'S', queryid::text, calls::text, rows::text, query FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
AND userid = (SELECT oid FROM pg_roles WHERE rolname = '%s')`, strings.ReplaceAll(d.AppRole, "'", ""))
	out, err := d.psql(ctx, "--csv", "-c", q)
	if err != nil {
		return nil, time.Time{}, err
	}
	r := csv.NewReader(bytes.NewReader(out))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil {
		return nil, time.Time{}, err
	}
	var res []Stmt
	var at time.Time
	for i, row := range rows {
		if i == 0 || len(row) < 5 {
			continue // header
		}
		switch row[0] {
		case "T":
			if sec, err := strconv.ParseFloat(row[1], 64); err == nil {
				at = time.Unix(int64(sec), int64((sec-math.Floor(sec))*1e9))
			}
		case "S":
			calls, _ := strconv.ParseInt(row[2], 10, 64)
			n, _ := strconv.ParseInt(row[3], 10, 64)
			res = append(res, Stmt{QueryID: row[1], Calls: calls, Rows: n, Query: row[4]})
		}
	}
	return res, at, nil
}

// Diff returns the activity between two snapshots.
func Diff(before, after []Stmt) []Delta {
	prev := map[string]Stmt{}
	for _, s := range before {
		prev[s.QueryID] = s
	}
	var out []Delta
	for _, s := range after {
		p := prev[s.QueryID]
		if s.Calls > p.Calls {
			out = append(out, Delta{Query: s.Query, Calls: s.Calls - p.Calls, Rows: s.Rows - p.Rows})
		}
	}
	return out
}

// ---------------------------------------------------------------- fingerprints

var (
	reQual  = regexp.MustCompile(`(?:"[^"]*"|\b[A-Za-z_][A-Za-z0-9_]*)\.([A-Za-z_"])`)
	reSpace = regexp.MustCompile(`\s+`)
	reParam = regexp.MustCompile(`\$(\d+)`)
)

var scalarKeys = []string{"Node Type", "Operation", "Relation Name", "Index Name", "Scan Direction", "Join Type",
	"Parent Relationship", "Subplan Name", "Strategy", "Function Name"}
var exprKeys = []string{"Output", "Index Cond", "Filter", "Recheck Cond", "Hash Cond", "Merge Cond", "Join Filter",
	"Sort Key", "Group Key", "One-Time Filter", "TID Cond", "Order By", "Presorted Key"}

func normExpr(s string) string {
	for i := 0; i < 4; i++ { // repeat: schema.table.column peels one qualifier per pass
		n := reQual.ReplaceAllString(s, "$1")
		if n == s {
			break
		}
		s = n
	}
	return reSpace.ReplaceAllString(strings.TrimSpace(strings.ReplaceAll(s, `"`, "")), " ")
}

func canonNode(n map[string]any) map[string]any {
	out := map[string]any{}
	for _, k := range scalarKeys {
		if v, ok := n[k].(string); ok {
			out[k] = v
		}
	}
	for _, k := range exprKeys {
		switch v := n[k].(type) {
		case string:
			out[k] = normExpr(v)
		case []any:
			list := make([]string, 0, len(v))
			for _, e := range v {
				if s, ok := e.(string); ok {
					list = append(list, normExpr(s))
				}
			}
			out[k] = list
		}
	}
	if plans, ok := n["Plans"].([]any); ok {
		var kids []any
		for _, p := range plans {
			if m, ok := p.(map[string]any); ok {
				kids = append(kids, canonNode(m))
			}
		}
		out["Plans"] = kids
	}
	return out
}

func renumber(s string) string {
	seen := map[string]int{}
	return reParam.ReplaceAllStringFunc(s, func(p string) string {
		if _, ok := seen[p]; !ok {
			seen[p] = len(seen) + 1
		}
		return "$" + strconv.Itoa(seen[p])
	})
}

// FingerprintPlan reduces EXPLAIN (FORMAT JSON) output to a stable digest.
func FingerprintPlan(raw []byte) (string, error) {
	var doc []struct {
		Plan map[string]any `json:"Plan"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &doc); err != nil || len(doc) == 0 || doc[0].Plan == nil {
		return "", fmt.Errorf("cannot parse EXPLAIN output (%v): %.200s", err, raw)
	}
	b, _ := json.Marshal(canonNode(doc[0].Plan))
	sum := sha256.Sum256([]byte(renumber(string(b))))
	return hex.EncodeToString(sum[:8]), nil
}

func cacheKey(sql string) string {
	return reSpace.ReplaceAllString(strings.TrimRight(strings.TrimSpace(sql), "; \t\r\n"), " ")
}

// ---------------------------------------------------------------- the form pg_stat_statements stores
//
// pg_stat_statements keeps every statement with its constants replaced by $n (numbered after the highest
// parameter the text already has) and, from PostgreSQL 18 on, with a list of constants or parameters inside
// IN (...) squashed to its first element, shown as IN ($1 /*, ... */). What the application executed is only
// known in that form, so the reference statements of orms/queries.yaml, which are plain SQL, are put into the
// same form before they are planned. Without that even the canonical text itself was "not canonical": a literal
// in `views + 1` became `views + $2` on one side only, and an IN list of ten parameters became IN ($1).

var (
	reParamNo = regexp.MustCompile(`\$(\d+)`)
	reInList  = regexp.MustCompile(`(?i)\bIN\s*\(\s*(\$\d+)(?:\s*,\s*\$\d+)+\s*\)`)
)

// squashLists reduces IN ($a, $b, ...) to IN ($a), as PostgreSQL 18's pg_stat_statements does. The length of
// the list is not lost: the rows each execution returns are checked separately.
func squashLists(sql string) string {
	return reInList.ReplaceAllString(sql, "IN ($1)")
}

func isIdentStart(c byte) bool {
	return c == '_' || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c >= 0x80
}
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// normalizeConstants replaces the numeric and single-quoted string constants of a plain SQL text by $n, in
// order of appearance, numbered after the highest parameter already in the text. Identifiers (also quoted
// ones), comments and parameters are left alone. Not handled, because the canonical statements have none:
// E” and dollar-quoted strings, signed numbers and type modifiers such as numeric(10,2).
func normalizeConstants(sql string) string {
	next := 0
	for _, m := range reParamNo.FindAllStringSubmatch(sql, -1) {
		if n, _ := strconv.Atoi(m[1]); n > next {
			next = n
		}
	}
	var b strings.Builder
	i := 0
	for i < len(sql) {
		c := sql[i]
		switch {
		case c == '\'': // string constant; '' is an escaped quote
			j := i + 1
			for j < len(sql) {
				if sql[j] == '\'' {
					if j+1 < len(sql) && sql[j+1] == '\'' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			next++
			fmt.Fprintf(&b, "$%d", next)
			i = j + 1
		case c == '"': // quoted identifier; "" is an escaped quote
			j := i + 1
			for j < len(sql) {
				if sql[j] == '"' {
					if j+1 < len(sql) && sql[j+1] == '"' {
						j += 2
						continue
					}
					break
				}
				j++
			}
			j = min(j+1, len(sql))
			b.WriteString(sql[i:j])
			i = j
		case c == '-' && i+1 < len(sql) && sql[i+1] == '-': // line comment
			j := strings.IndexByte(sql[i:], '\n')
			if j < 0 {
				j = len(sql) - i
			}
			b.WriteString(sql[i : i+j])
			i += j
		case c == '/' && i+1 < len(sql) && sql[i+1] == '*': // block comment
			j := strings.Index(sql[i+2:], "*/")
			end := len(sql)
			if j >= 0 {
				end = i + 2 + j + 2
			}
			b.WriteString(sql[i:end])
			i = end
		case c == '$': // parameter $n
			j := i + 1
			for j < len(sql) && isDigit(sql[j]) {
				j++
			}
			b.WriteString(sql[i:j])
			i = j
		case isIdentStart(c): // identifier or keyword, digits and $ inside it belong to it
			j := i + 1
			for j < len(sql) && (isIdentStart(sql[j]) || isDigit(sql[j]) || sql[j] == '$') {
				j++
			}
			b.WriteString(sql[i:j])
			i = j
		case isDigit(c): // numeric constant: 12, 1.5, 1e-3
			j := i
			for j < len(sql) && isDigit(sql[j]) {
				j++
			}
			if j+1 < len(sql) && sql[j] == '.' && isDigit(sql[j+1]) {
				j++
				for j < len(sql) && isDigit(sql[j]) {
					j++
				}
			}
			if j < len(sql) && (sql[j] == 'e' || sql[j] == 'E') {
				k := j + 1
				if k < len(sql) && (sql[k] == '+' || sql[k] == '-') {
					k++
				}
				if k < len(sql) && isDigit(sql[k]) {
					for k < len(sql) && isDigit(sql[k]) {
						k++
					}
					j = k
				}
			}
			next++
			fmt.Fprintf(&b, "$%d", next)
			i = j
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String()
}

// storedForm is a plain SQL text as pg_stat_statements would store it.
func storedForm(sql string) string { return squashLists(normalizeConstants(sql)) }

func (d *DB) fingerprint(ctx context.Context, sql string) (string, error) {
	return d.fingerprintOf(ctx, sql, false)
}

// fingerprintCanonical fingerprints a reference statement (plain SQL from orms/queries.yaml).
func (d *DB) fingerprintCanonical(ctx context.Context, sql string) (string, error) {
	return d.fingerprintOf(ctx, sql, true)
}

// fingerprintOf plans sql. An executed statement comes out of pg_stat_statements already normalised and is only
// squashed again (idempotent); a reference statement is put into that form first.
func (d *DB) fingerprintOf(ctx context.Context, sql string, canonical bool) (string, error) {
	key := cacheKey(sql)
	if canonical {
		key = "canonical:" + key
	}
	d.mu.Lock()
	if fp, ok := d.fp[key]; ok {
		d.mu.Unlock()
		return fp, nil
	}
	d.mu.Unlock()
	text := strings.TrimRight(strings.TrimSpace(sql), "; \t\r\n")
	if canonical {
		text = storedForm(text)
	} else {
		text = squashLists(text)
	}
	out, err := d.psql(ctx, "-At", "-c", "EXPLAIN (VERBOSE, COSTS OFF, GENERIC_PLAN, FORMAT JSON) "+text)
	if err != nil {
		return "", err
	}
	fp, err := FingerprintPlan(out)
	if err != nil {
		return "", err
	}
	d.mu.Lock()
	d.fp[key] = fp
	d.mu.Unlock()
	return fp, nil
}

// Refresh recomputes the canonical fingerprints in the database's CURRENT state and forgets every cached
// fingerprint. A generic plan depends on the table statistics (index scan or bitmap scan, join order), so
// a reference computed once at startup can differ from the plan of an identical statement analysed later,
// after resets and ANALYZE, and an honest ORM would look "not canonical". Comparing both in the same state
// removes that false alarm without weakening the check: genuinely different SQL still plans differently.
func (d *DB) Refresh(ctx context.Context, canon []Canon) {
	d.mu.Lock()
	d.fp = map[string]string{}
	d.mu.Unlock()
	for i := range canon {
		if fp, err := d.fingerprintCanonical(ctx, canon[i].SQL); err == nil {
			canon[i].Fingerprint = fp
		}
	}
}

// Prepare computes the reference fingerprints of every canonical statement.
func (d *DB) Prepare(ctx context.Context, f *File) error {
	for ep, stmts := range f.Endpoints {
		for i := range stmts {
			fp, err := d.fingerprintCanonical(ctx, stmts[i].SQL)
			if err != nil {
				return fmt.Errorf("canonical statement %s/%s: %w", ep, stmts[i].Name, err)
			}
			stmts[i].Fingerprint = fp
		}
	}
	return nil
}

// ---------------------------------------------------------------- verification

var reTx = regexp.MustCompile(`(?i)^\s*(begin|start\s+transaction|commit|end|rollback|savepoint|release)\b`)
var reDML = regexp.MustCompile(`(?i)^\s*(\(\s*)*(select|insert|update|delete|with|values|table)\b`)

// Session-level chatter that drivers emit when a connection is opened. Anything else that is not
// a canonical statement (for example SET synchronous_commit = off) is reported as unexpected.
var setupRes = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^\s*set\s+(session\s+)?(client_min_messages|time\s+zone|timezone|datestyle|extra_float_digits|application_name|client_encoding|standard_conforming_strings|search_path)\b`),
	regexp.MustCompile(`(?i)^\s*(show|discard|deallocate|reset)\b`),
	regexp.MustCompile(`(?i)\bfrom\s+(pg_catalog\.)?(pg_type|pg_namespace|pg_class|pg_attribute|pg_range|pg_enum|pg_settings)\b`),
	regexp.MustCompile(`(?i)^\s*select\s+(version|current_schema|current_setting|pg_backend_pid|current_database)\s*\(`),
}

func isSetup(q string) bool {
	for _, re := range setupRes {
		if re.MatchString(q) {
			return true
		}
	}
	return false
}

func trunc(s string) string {
	s = reSpace.ReplaceAllString(strings.TrimSpace(s), " ")
	if len(s) > 220 {
		return s[:220] + "…"
	}
	return s
}

// Check compares what the application executed with the canonical statements of one endpoint.
// requests is the number of HTTP requests served in the window; slack absorbs requests that are
// in flight at the window edges. It returns the audit and the average number of canonical
// statements executed per request.
func (d *DB) Check(ctx context.Context, canon []Canon, observed []Delta, requests, slack float64) (model.SQLAudit, float64) {
	byFP := map[string]int{}
	for i, c := range canon {
		byFP[c.Fingerprint] = i
	}
	type tot struct{ calls, rows int64 }
	got := make([]tot, len(canon))
	a := model.SQLAudit{}
	var dataCalls int64
	for _, o := range observed {
		if o.Calls <= 0 {
			continue
		}
		role := "unexpected"
		switch {
		case reTx.MatchString(o.Query):
			role = "transaction"
		case isSetup(o.Query):
			role = "session-setup"
		default:
			if !reDML.MatchString(o.Query) { // e.g. SET synchronous_commit = off, CREATE ..., ALTER ...
				a.Problems = append(a.Problems, "unexpected non-query statement: "+trunc(o.Query))
				break
			}
			fp, err := d.fingerprint(ctx, o.Query)
			if err != nil {
				a.Problems = append(a.Problems, fmt.Sprintf("cannot analyse statement (%v): %s", err, trunc(o.Query)))
			} else if i, ok := byFP[fp]; ok {
				role = "canonical:" + canon[i].Name
				got[i].calls += o.Calls
				got[i].rows += o.Rows
				dataCalls += o.Calls
			} else {
				a.Problems = append(a.Problems, "not one of the canonical queries: "+trunc(o.Query))
			}
		}
		a.Observed = append(a.Observed, model.StmtObs{Query: trunc(o.Query), Calls: o.Calls, Rows: o.Rows, Role: role})
	}
	for i, c := range canon {
		want, have := float64(c.Calls)*requests, float64(got[i].calls)
		tol := math.Max(want*0.02, slack)
		switch {
		case have < want-tol:
			a.Problems = append(a.Problems, fmt.Sprintf("%s: executed %.0f times for %.0f requests (expected %d per request): cached or skipped?", c.Name, have, requests, c.Calls))
		case have > want+tol:
			a.Problems = append(a.Problems, fmt.Sprintf("%s: executed %.0f times for %.0f requests (expected %d per request): extra queries (N+1)?", c.Name, have, requests, c.Calls))
		}
		if got[i].calls > 0 {
			if avg := float64(got[i].rows) / float64(got[i].calls); math.Abs(avg-float64(c.Rows)) > 0.01*float64(c.Rows)+0.001 {
				a.Problems = append(a.Problems, fmt.Sprintf("%s: %.2f rows per execution, expected %d", c.Name, avg, c.Rows))
			}
		}
	}
	a.OK = len(a.Problems) == 0
	per := 0.0
	if requests > 0 {
		per = float64(dataCalls) / requests
	}
	return a, per
}
