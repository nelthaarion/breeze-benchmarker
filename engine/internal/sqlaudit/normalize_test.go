package sqlaudit

import (
	"strings"
	"testing"
)

// What pg_stat_statements stores is the only form in which the statements an application ran are known. These
// cases are texts taken from a real PostgreSQL 18 (see the audit failures they replace).
func TestNormalizeConstantsMatchesWhatPgStatStatementsStores(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"UPDATE posts SET views = views + 1 WHERE user_id = $1", "UPDATE posts SET views = views + $2 WHERE user_id = $1"},
		{"SELECT 1", "SELECT $1"},
		{"SELECT a FROM t WHERE b = 'x''y' AND c > 10 AND d < 2.5", "SELECT a FROM t WHERE b = $1 AND c > $2 AND d < $3"},
		{"SELECT 1e-3, 12.5e2", "SELECT $1, $2"},
		{`SELECT "Col1", t2.x1 FROM "t 1" AS t2 WHERE t2.x1 = $3`, `SELECT "Col1", t2.x1 FROM "t 1" AS t2 WHERE t2.x1 = $3`}, // identifiers and parameters stay
		{"SELECT /* 5 */ a -- 7\nFROM t WHERE x = 3", "SELECT /* 5 */ a -- 7\nFROM t WHERE x = $1"},                          // comments stay
		{"SELECT x FROM t LIMIT $1 OFFSET $2", "SELECT x FROM t LIMIT $1 OFFSET $2"},
		{`SELECT "a""1" FROM t WHERE y = 2`, `SELECT "a""1" FROM t WHERE y = $1`}, // an escaped quote inside an identifier
	} {
		if got := normalizeConstants(c.in); got != c.want {
			t.Errorf("normalizeConstants(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

func TestSquashListsReducesAnInListToItsFirstElement(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"WHERE post_id IN ($1,$2,$3) ORDER BY id", "WHERE post_id IN ($1) ORDER BY id"},
		{"WHERE a = $1 AND b IN ( $2 , $3 ,$4 )", "WHERE a = $1 AND b IN ($2)"},
		{"WHERE b NOT IN ($5, $6)", "WHERE b NOT IN ($5)"},
		{"WHERE post_id IN ($1 /*, ... */) ORDER BY id", "WHERE post_id IN ($1 /*, ... */) ORDER BY id"}, // PostgreSQL 18 already wrote it squashed
		{"WHERE post_id IN ($1)", "WHERE post_id IN ($1)"},
		{"VALUES ($1,$2,$3,$4),($5,$6,$7,$8)", "VALUES ($1,$2,$3,$4),($5,$6,$7,$8)"}, // row lists are not IN lists
	} {
		if got := squashLists(c.in); got != c.want {
			t.Errorf("squashLists(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
}

// The reference statements, put in stored form, must read exactly like the texts the database showed in the failing
// audits: that is what made them comparable.
func TestCanonicalStatementsInStoredForm(t *testing.T) {
	f, err := Load("../../../orms/queries.yaml")
	if err != nil {
		t.Skipf("orms/queries.yaml not reachable from here: %v", err)
	}
	want := map[string]string{
		"bump_views": "UPDATE posts SET views = views + $2 WHERE user_id = $1",
		"comments":   "SELECT id, post_id, body FROM comments WHERE post_id IN ($1) ORDER BY id",
	}
	seen := 0
	for _, stmts := range f.Endpoints {
		for _, s := range stmts {
			if w, ok := want[s.Name]; ok {
				seen++
				if got := storedForm(cacheKey(s.SQL)); got != w {
					t.Errorf("%s in stored form is %q, want %q", s.Name, got, w)
				}
			}
		}
	}
	if seen != len(want) {
		t.Fatalf("expected to find %d canonical statements, found %d", len(want), seen)
	}
}

// An executed statement is already in stored form: normalising it again must not change what it means. Constants
// are only ever replaced in reference statements; an observed text is merely squashed.
func TestObservedTextsAreNotRewrittenBeyondSquashing(t *testing.T) {
	obs := `INSERT INTO "users" ("name") VALUES ($1),($2) RETURNING "id" /* numeric(10,2) 5 */`
	if got := squashLists(obs); got != obs {
		t.Fatalf("an observed text must survive unchanged: %q", got)
	}
	if !strings.Contains(storedForm("SELECT 5"), "$1") {
		t.Fatal("a reference statement's constants are replaced")
	}
}
