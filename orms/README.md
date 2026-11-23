# Adding an ORM

```
orms/<language>/<name>/
  benchmark.yaml        name, version, raw_sql: [endpoints executed through raw SQL]
  store.go | store.js   the data-access class (Go: NewStore returning harness.Store; Node: create({url, poolSize}))
  go.mod/go.sum | package.json   dependencies only
```

You write **only the data-access layer**. HTTP routing, parameter parsing, JSON, the server, the Dockerfile and the
sandbox are the platform's shared harness for the language (`orms/<language>/_platform/`), so differences between ORMs
are differences between ORMs. Copy a sibling (`go/gorm`, `node/sequelize`) and adapt it.

Before opening a PR run `make verify KIND=orm LANGUAGE=go DIR=<yourdir>`: it runs exactly what CI runs (static rules, build,
audits including the PostgreSQL SQL audit, and a short measured run) and fails on the first thing that is not valid. A PR
that adds or changes an ORM must not touch platform-owned files (`_platform/`, `queries.yaml`, `engine/`, `db/`, workflows);
those go in a separate PR for maintainer review. Every ORM gets the same total number of database connections
(`DB_POOL_SIZE`) whatever the language; Node.js workers split that pool between them.

## The interface

| Method | Returns |
|---|---|
| `Single(id)` | user `{id,name,email,country,age}` or not found |
| `Multiple(limit, offset)` | users ordered by id |
| `Complex(country, minViews)` | top 20 published posts joined with their author and a comment count |
| `Insert(user)` | new id |
| `BulkInsert(users)` | number of rows (10 users, one statement) |
| `Update(userId)` | rows updated (`views = views + 1` on the user's posts) |
| `Delete(id)` | rows deleted (one `scratch` row) |
| `Relations(userId)` | user, its 10 posts, 3 comments each |

Go: implement `harness.Store` and `func NewStore(harness.Config) (harness.Store, error)`. Node: export
`create({url, poolSize})` returning `{single, multiple, complex, insert, bulkInsert, update, remove, relations}`.
Use `poolSize` for the pool (identical for every ORM). Configuration never comes from the environment.

## Same queries

[`queries.yaml`](queries.yaml) is the canonical SQL (statements, executions per request, rows per execution). Your ORM
must run **exactly those queries**: same tables, columns in the same order, predicates, ordering, limits, same number of
statements per request. Quoting, aliases and bound-vs-inlined parameters do not matter; everything else does.

* Prefer the ORM's native API; shape it (select list, `RETURNING id`, no `LIMIT 1` where the canonical SQL has none,
  batched relation loading) until it produces the canonical statement.
* If the ORM cannot, run the canonical text through its raw facility: `harness.SQL(endpoint, name)` /
  `sql(endpoint, name)` (and `QMarks` / `qmarks` for `?` placeholders), and list the endpoint under `raw_sql:`.
  Raw usage is shown as a badge on the dashboard.
* The engine fingerprints your statements through PostgreSQL (`pg_stat_statements` + `EXPLAIN GENERIC_PLAN`) and
  fails endpoints that differ, run extra queries (N+1), run fewer (caching) or touch a different number of rows.

## Rules

* Connection role `bench_app`: DML only; no DDL, temp tables, functions or extensions.
* No session or engine tuning (`synchronous_commit`, `fsync`, ...), no result caching, no in-process caches of query results.
* Same lint rules as frameworks (flat files, no processes/syscalls/native addons, no environment access, no mention of the
  load generator).

## BreezeORM

`orms/go/breezeorm` uses BreezeORM's native builder (`Model[T].Where/OrderBy/Limit/Offset/Find/Create/Delete`) on the native pgx
driver through the module's own adapter (`orm.OpenDriver(pgxadapter.Open(pool), dialect.Postgres{})`). `orm_complex`,
`orm_bulk_insert` and `orm_update` run the canonical SQL through the adapter's pgx pool (declared under `raw_sql`), because the
builder has no correlated sub-select, no `INSERT .. RETURNING` for batches and no column expressions (`views = views + 1`).
