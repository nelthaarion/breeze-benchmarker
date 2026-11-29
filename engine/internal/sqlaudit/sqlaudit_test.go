package sqlaudit

import (
	"context"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// Plans as PostgreSQL would print them for the "same" query written by two different ORMs.
const planCanonical = `[{"Plan": {"Node Type": "Index Scan", "Parallel Aware": false, "Scan Direction": "Forward",
 "Index Name": "users_pkey", "Relation Name": "users", "Schema": "public", "Alias": "users",
 "Output": ["id", "name", "email"], "Index Cond": "(users.id = $1)"}}]`

const planSequelize = `[{"Plan": {"Node Type": "Index Scan", "Scan Direction": "Forward",
 "Index Name": "users_pkey", "Relation Name": "users", "Schema": "public", "Alias": "User",
 "Output": ["\"User\".id", "\"User\".name", "\"User\".email"], "Index Cond": "(\"User\".id = $2)"}}]`

const planDifferentColumns = `[{"Plan": {"Node Type": "Index Scan", "Scan Direction": "Forward",
 "Index Name": "users_pkey", "Relation Name": "users", "Alias": "users",
 "Output": ["id", "name", "email", "created_at"], "Index Cond": "(users.id = $1)"}}]`

const planWithLimit = `[{"Plan": {"Node Type": "Limit", "Plans": [{"Node Type": "Index Scan", "Parent Relationship": "Outer",
 "Scan Direction": "Forward", "Index Name": "users_pkey", "Relation Name": "users", "Alias": "users",
 "Output": ["id", "name", "email"], "Index Cond": "(users.id = $1)"}], "Output": ["id", "name", "email"]}}]`

func fp(t *testing.T, plan string) string {
	t.Helper()
	f, err := FingerprintPlan([]byte(plan))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestFingerprintIgnoresAliasesQuotingAndParamNumbers(t *testing.T) {
	if fp(t, planCanonical) != fp(t, planSequelize) {
		t.Fatal("alias/quoting/param-number differences must not change the fingerprint")
	}
}

func TestFingerprintSeesRealDifferences(t *testing.T) {
	base := fp(t, planCanonical)
	if base == fp(t, planDifferentColumns) {
		t.Error("extra output column must change the fingerprint")
	}
	if base == fp(t, planWithLimit) {
		t.Error("an added LIMIT node must change the fingerprint")
	}
	if _, err := FingerprintPlan([]byte("not json")); err == nil {
		t.Error("garbage must be an error")
	}
}

func TestNormExpr(t *testing.T) {
	cases := map[string]string{
		`("User".id = $1)`:                 `(id = $1)`,
		`public.users.id`:                  `id`,
		`(p.published AND (p.views >= $1))`: `(published AND (views >= $1))`,
		`nextval('users_id_seq'::regclass)`: `nextval('users_id_seq'::regclass)`,
	}
	for in, want := range cases {
		if got := normExpr(in); got != want {
			t.Errorf("normExpr(%q) = %q, want %q", in, got, want)
		}
	}
}

func seeded(t *testing.T) (*DB, []Canon) {
	d := New("postgres://unused", "bench_app")
	canon := []Canon{{Name: "user", SQL: "SELECT id FROM users WHERE id = $1", Calls: 1, Rows: 1}}
	canon[0].Fingerprint = "FP-USER"
	d.fp[cacheKey("SELECT id FROM users WHERE id = $1")] = "FP-USER"
	d.fp[cacheKey(`SELECT "id" FROM "users" AS "User" WHERE "User"."id" = $1`)] = "FP-USER" // an ORM spelling of the same query
	d.fp[cacheKey("SELECT id, email FROM users WHERE id = $1")] = "FP-OTHER"
	return d, canon
}

func TestCheckAcceptsEquivalentStatementsAndIgnoresTransactions(t *testing.T) {
	d, canon := seeded(t)
	obs := []Delta{
		{Query: `SELECT "id" FROM "users" AS "User" WHERE "User"."id" = $1`, Calls: 100, Rows: 100},
		{Query: "BEGIN", Calls: 100}, {Query: "COMMIT", Calls: 100},
		{Query: "SET client_min_messages TO warning", Calls: 10},
	}
	a, per := d.Check(context.Background(), canon, obs, 100, 0)
	if !a.OK || per != 1 {
		t.Fatalf("%+v per=%v", a, per)
	}
	roles := map[string]bool{}
	for _, o := range a.Observed {
		roles[o.Role] = true
	}
	if !roles["canonical:user"] || !roles["transaction"] || !roles["session-setup"] {
		t.Fatalf("roles: %v", roles)
	}
}

func TestCheckCatchesCheating(t *testing.T) {
	d, canon := seeded(t)
	ctx := context.Background()
	cases := map[string]struct {
		obs  []Delta
		want string
	}{
		"cached results":    {[]Delta{{Query: "SELECT id FROM users WHERE id = $1", Calls: 30, Rows: 30}}, "cached or skipped"},
		"n+1":               {[]Delta{{Query: "SELECT id FROM users WHERE id = $1", Calls: 300, Rows: 300}}, "extra queries"},
		"different query":   {[]Delta{{Query: "SELECT id, email FROM users WHERE id = $1", Calls: 100, Rows: 100}}, "not one of the canonical"},
		"unsafe session":    {[]Delta{{Query: "SET synchronous_commit = off", Calls: 5}, {Query: "SELECT id FROM users WHERE id = $1", Calls: 100, Rows: 100}}, "unexpected non-query statement"},
		"wrong row volume":  {[]Delta{{Query: "SELECT id FROM users WHERE id = $1", Calls: 100, Rows: 250}}, "rows per execution"},
	}
	for name, c := range cases {
		a, _ := d.Check(ctx, canon, c.obs, 100, 0)
		joined := strings.Join(a.Problems, "|")
		if a.OK || !strings.Contains(joined, c.want) {
			t.Errorf("%s: want problem containing %q, got ok=%v %q", name, c.want, a.OK, joined)
		}
	}
	// slack tolerates in-flight requests at the window edges
	if a, _ := d.Check(ctx, canon, []Delta{{Query: "SELECT id FROM users WHERE id = $1", Calls: 96, Rows: 96}}, 100, 5); !a.OK {
		t.Errorf("slack should absorb 4 in-flight requests: %+v", a.Problems)
	}
}

func TestDiff(t *testing.T) {
	b := []Stmt{{QueryID: "1", Calls: 10, Rows: 10, Query: "q1"}}
	a := []Stmt{{QueryID: "1", Calls: 25, Rows: 40, Query: "q1"}, {QueryID: "2", Calls: 3, Rows: 3, Query: "q2"}, {QueryID: "9", Calls: 0}}
	d := Diff(b, a)
	if len(d) != 2 || d[0].Calls != 15 || d[0].Rows != 30 || d[1].Query != "q2" {
		t.Fatalf("%+v", d)
	}
}

// The shipped canonical file must be well-formed: every endpoint present, parameters used in order.
func TestShippedCanonicalFile(t *testing.T) {
	const path = "../../../orms/queries.yaml"
	if _, err := os.Stat(path); err != nil {
		t.Skip("orms/queries.yaml not in the build context")
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, ep := range []string{"orm_single", "orm_multiple", "orm_complex", "orm_insert", "orm_bulk_insert", "orm_update", "orm_delete", "orm_relations"} {
		stmts := f.Endpoints[ep]
		if len(stmts) == 0 {
			t.Errorf("%s missing", ep)
		}
		for _, s := range stmts {
			next := 1
			for _, m := range regexp.MustCompile(`\$(\d+)`).FindAllStringSubmatch(s.SQL, -1) {
				n, _ := strconv.Atoi(m[1])
				if n > next {
					t.Errorf("%s/%s: $%d appears before $%d", ep, s.Name, n, next)
				}
				if n == next {
					next++
				}
			}
		}
	}
	if len(f.Endpoints["orm_relations"]) != 3 {
		t.Error("relations must be exactly three statements")
	}
}
