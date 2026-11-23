package sqlaudit

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// TestAuditAgainstRealPostgres runs ORM-style statements against a real PostgreSQL (the audit's behaviour depends
// on what pg_stat_statements writes, which differs between versions: PostgreSQL 18 squashes IN lists) and checks the
// verdicts. It needs the benchmark database from db/init, psql 16+ (\bind), and two URLs:
//
//	BENCH_TEST_DB_URL   superuser, e.g. postgres://bench:bench@localhost:5432/bench?sslmode=disable
//	BENCH_TEST_APP_URL  the restricted role bench_app on the same database
//
// Without them the test is skipped. Every statement is run 30 times, like the audit does.
func TestAuditAgainstRealPostgres(t *testing.T) {
	su, app := os.Getenv("BENCH_TEST_DB_URL"), os.Getenv("BENCH_TEST_APP_URL")
	if su == "" || app == "" {
		t.Skip("BENCH_TEST_DB_URL and BENCH_TEST_APP_URL not set")
	}
	f, err := Load("../../../orms/queries.yaml")
	if err != nil {
		t.Skipf("orms/queries.yaml not reachable from here: %v", err)
	}
	run := func(sql string, params ...string) {
		t.Helper()
		script := sql + " \\bind " + strings.Join(params, " ") + " \\g\n"
		if len(params) == 1 && params[0] == "@simple" { // literal values, no parameters: how Sequelize inlines IN lists
			script = sql + ";\n"
		}
		cmd := exec.Command("psql", app, "-X", "-q", "-At", "-v", "ON_ERROR_STOP=1", "-f", "-")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("psql: %v\n%s", err, out)
		}
	}
	ctx := context.Background()
	db := New(su, "bench_app")
	if err := db.CheckServer(ctx); err != nil {
		t.Skipf("database not usable: %v", err)
	}
	if err := db.Prepare(ctx, f); err != nil {
		t.Fatalf("reference statements must be plannable: %v", err)
	}
	// the reading carries the database server's own clock (the runner cuts its window with it)
	if _, at, err := db.SnapshotAt(ctx); err != nil || at.IsZero() || time.Since(at) > 5*time.Second || time.Until(at) > 5*time.Second {
		t.Fatalf("a snapshot must carry the server's clock, got %v (%v)", at, err)
	}
	nonce := time.Now().UnixNano() % 1_000_000_000

	insert10 := func(quoted, withID bool) string {
		var rows []string
		for k := 0; k < 10; k++ {
			if withID {
				rows = append(rows, fmt.Sprintf("(DEFAULT,$%d,$%d,$%d,$%d)", 4*k+1, 4*k+2, 4*k+3, 4*k+4))
			} else {
				rows = append(rows, fmt.Sprintf("($%d,$%d,$%d,$%d)", 4*k+1, 4*k+2, 4*k+3, 4*k+4))
			}
		}
		cols, tbl, ret := "name, email, country, age", "users", "id"
		if quoted {
			cols, tbl, ret = `"name","email","country","age"`, `"users"`, `"id"`
			if withID {
				cols = `"id",` + cols
			}
		}
		return fmt.Sprintf("INSERT INTO %s (%s) VALUES %s RETURNING %s", tbl, cols, strings.Join(rows, ","), ret)
	}
	const posts = "SELECT id, user_id, title FROM posts WHERE user_id = $1 ORDER BY id"
	const user = "SELECT id, name, email, country, age FROM users WHERE id = $1"
	const comments = "SELECT id, post_id, body FROM comments WHERE post_id IN ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ORDER BY id"
	ids := []string{"1", "2", "3", "4", "5", "6", "7", "8", "9", "10"}

	type stmt struct {
		sql    string
		params []string // "@10" = ten fresh users (name, email, country, age) per request
	}
	cases := []struct {
		name, endpoint string
		stmts          []stmt
		ok             bool
		role           string // an observed statement must have been recognised as this canonical one
	}{
		{"canonical text with the literal increment", "orm_update", []stmt{{"UPDATE posts SET views = views + 1 WHERE user_id = $1", []string{"5"}}}, true, "canonical:bump_views"},
		{"increment as a bound parameter", "orm_update", []stmt{{"UPDATE posts SET views = views + $2 WHERE user_id = $1", []string{"5", "1"}}}, true, ""},
		{"quoted identifiers", "orm_update", []stmt{{`UPDATE "posts" SET "views"=views + 1 WHERE "user_id" = $1`, []string{"5"}}}, true, ""},
		{"parameters in the other order", "orm_update", []stmt{{`UPDATE "posts" SET "views"=views + $1 WHERE user_id = $2`, []string{"1", "5"}}}, true, ""},
		{"posts, comments with an IN list of ten, user", "orm_relations", []stmt{{posts, []string{"5"}}, {comments, ids}, {user, []string{"5"}}}, true, "canonical:comments"},
		{"one statement without literals or lists", "orm_single", []stmt{{user, []string{"5"}}}, true, ""},
		{"multi-row insert, four columns", "orm_bulk_insert", []stmt{{insert10(false, false), []string{"@10"}}}, true, "canonical:users"},
		{"multi-row insert, Sequelize with fields (no id), quoted", "orm_bulk_insert", []stmt{{insert10(true, false), []string{"@10"}}}, true, "canonical:users"},
		{"Sequelize comments: alias, quotes, literal IN list", "orm_relations", []stmt{{`SELECT "id", "post_id", "body" FROM "comments" AS "Comment" WHERE "Comment"."post_id" IN (1,2,3,4,5,6,7,8,9,10) ORDER BY "Comment"."id" ASC`, []string{"@simple"}}}, false, "canonical:comments"}, // user and posts were not run: only the comments statement is recognised
		// what must still be rejected
		{"multi-row insert with id DEFAULT in every row (a different plan)", "orm_bulk_insert", []stmt{{insert10(true, true), []string{"@10"}}}, false, ""},
		{"comments with an extra column", "orm_relations", []stmt{{posts, []string{"5"}}, {"SELECT id, post_id, body, user_id FROM comments WHERE post_id IN ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ORDER BY id", ids}, {user, []string{"5"}}}, false, ""},
		{"update filtered by id instead of user_id", "orm_update", []stmt{{"UPDATE posts SET views = views + 1 WHERE id = $1", []string{"5"}}}, false, ""},
		{"comments through = ANY of an array parameter", "orm_relations", []stmt{{posts, []string{"5"}}, {"SELECT id, post_id, body FROM comments WHERE post_id = ANY($1::int[]) ORDER BY id", []string{"{1,2,3,4,5,6,7,8,9,10}"}}, {user, []string{"5"}}}, false, ""},
		{"select * instead of the five columns", "orm_single", []stmt{{"SELECT * FROM users WHERE id = $1", []string{"5"}}}, false, ""},
	}
	for ci, c := range cases {
		c := c
		t.Run(c.name, func(t *testing.T) {
			canon := f.Endpoints[c.endpoint]
			db.Refresh(ctx, canon)
			before, err := db.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range c.stmts {
				for i := 0; i < 30; i++ {
					params := append([]string{}, s.params...)
					if len(params) == 1 && params[0] == "@10" {
						params = nil
						for k := 0; k < 10; k++ {
							params = append(params, fmt.Sprintf("n%d", k), fmt.Sprintf("u%d-%d-%d-%d@x.io", nonce, ci, i, k), "NL", "30")
						}
					}
					run(s.sql, params...)
				}
			}
			after, err := db.Snapshot(ctx)
			if err != nil {
				t.Fatal(err)
			}
			a, _ := db.Check(ctx, canon, Diff(before, after), 30, 0)
			if a.OK != c.ok {
				t.Fatalf("verdict %v, want %v; problems: %v", a.OK, c.ok, a.Problems)
			}
			if c.role != "" {
				found := false
				for _, o := range a.Observed {
					found = found || o.Role == c.role
				}
				if !found {
					t.Fatalf("no observed statement was recognised as %s: %+v", c.role, a.Observed)
				}
			}
		})
	}
}
