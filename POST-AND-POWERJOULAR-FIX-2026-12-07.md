# POST workload and PowerJoular process discovery fix

## Problems confirmed from the run log

1. The v1 contract includes `POST /user`. `.tasks/workloads.rb` correctly maps it to `.load_scripts/user_post.lua`, and the repository README documents that workload as an empty `text/plain` body, but the Lua file was absent. Warmup therefore stopped with `zrk: ... user_post.lua: FileNotFound`.
2. `.tasks/powerjoular_measure.rb` invoked `docker top <container> -eo comm`. Docker requires a PID column in the `ps` output used by `docker top`; omitting it caused `Couldn't find PID field in ps output` before PowerJoular could start monitoring.
3. `run.sh` did not check the warmup exit status, so it continued into collection after warmup had failed. That allowed collection to run against an invalid/incomplete benchmark sequence.

## Changes

- Added `.load_scripts/user_post.lua`: sends `POST /user` with an empty `text/plain` body, matching the repository README and existing v1 contract.
- Updated `.tasks/powerjoular_measure.rb` to request `pid,comm` from `docker top`, parse only rows with a numeric PID, and pass the command name to PowerJoular.
- Updated `run.sh` to stop immediately on warmup failure, unbuild the framework container, and skip collection.
- Added a workload spec asserting the `POST /user` script exists.

## Validation performed

- `ruby -c` passed for `.tasks/powerjoular_measure.rb`, `.tasks/workloads.rb`, and `.spec/workloads_spec.rb`.
- `bash -n run.sh` passed.
- `make -n -f go/breeze/.Makefile warmup` passed command expansion with the previously missing Lua script now present.
- Static inspection confirms all referenced shared Lua workload scripts exist.

## Not validated in this environment

- Docker integration and a real `docker top -eo pid,comm` invocation: Docker CLI/daemon is not available in the patch environment.
- Actual PowerJoular/RAPL sampling and full end-to-end benchmark run.
- RSpec execution: Bundler is not installed in the patch environment.

The GET figures in the supplied log are valid direct smoke-test observations for those two GET routes, but they are not a complete benchmark run because warmup and energy collection failed.
