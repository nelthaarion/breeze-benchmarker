# Path portability fix

## Root cause

The generated `.Makefile` files embedded the absolute checkout path captured when
`rake config` was last run. After the checkout directory was renamed, `run.sh`
continued using those stale commands. In addition, `saturation.rb` and
`latency_rate.rb` paths were not consistently shell-escaped, and `run.sh` passed
some Makefile paths without quoting.

## Changes

- Added `rake makefiles`, which regenerates all framework `.Makefile` files
  without rebuilding Dockerfiles.
- Changed generated Makefile paths to be repository-root-relative rather than
  embedding the absolute checkout path.
- Shell-escaped generated saturation/latency script arguments and related paths.
- Updated `run.sh` to resolve the repository root from its own location, change
  into that directory, regenerate Makefiles at startup, quote Makefile paths,
  preserve paths containing spaces while reading framework lists, and use a
  temporary list file instead of `~/list.txt`.
- Made `run.sh` read `CONCURRENCIES` from `.env` when it is not already set in
  the environment, keeping its pre-created result directories aligned with
  the levels generated into the Makefiles.
- Regenerated all 450 framework Makefiles in this archive so they contain no
  stale checkout path.
- Removed the transient `r.txt` run log from the project archive.

## Validation

- `rake makefiles` completed successfully for all framework configurations.
- Regenerated Makefiles contain relative paths and no embedded old checkout
  path.
- `make -n -f go/breeze/.Makefile collect-64.gnet` completed successfully.
- The same generation and dry-run checks passed with the checkout located in a
  directory containing spaces.
- `bash -n run.sh` and `ruby -c .tasks/config.rake` passed.
- RSpec: 23 examples, 15 passed, 8 failed. All 8 failures are in the existing
  `results_problems` tests and originate from `.tasks/helpers.rb:127`, where
  `it` is used as an implicit block parameter in a way that resolves to the
  RSpec `it` DSL method under the Ruby 3.3 runtime used for this check. This
  code was not changed by the path fix.
- Full Docker benchmark execution and real PowerJoular/RAPL measurements were
  not run in this validation environment.
