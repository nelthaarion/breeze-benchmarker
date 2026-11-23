module bench

go 1.23.0

require (
	github.com/jackc/pgx/v5 v5.5.5
	github.com/nelthaarion/breezeorm v0.0.0-20261107184303-4a6c5acb00f1
	github.com/nelthaarion/breezeorm/pgxadapter v0.0.0-20261107184303-4a6c5acb00f1
)

// pgxadapter's own go.mod points at the root module with a placeholder version (it uses a local replace
// during development); resolve that placeholder to the same published commit.
replace github.com/nelthaarion/breezeorm v0.0.0-00010101000000-000000000000 => github.com/nelthaarion/breezeorm v0.0.0-20261107184303-4a6c5acb00f1
