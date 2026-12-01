# Sequential benchmark container lifecycle

Each measurement session checks that no previous benchmark containers remain on the configured Docker network, starts one container, benchmarks it, and waits for Docker to remove it before continuing. Cleanup runs even on benchmark errors and cancellation. If Docker cannot confirm removal within 30 seconds, the run stops rather than starting another adapter. Startup removes stale labeled benchmark containers on the configured network only, after acquiring the runner lock. The runner does not kill unrelated host processes or remove unlabeled containers.

The benchmark uses two passes: capacity and fixed-rate. An adapter can start again in the second pass, but the two passes never overlap benchmark containers. Parallel image builds do not start competing measurement sessions.

Port 8080 is private to each container on Compose's internal `benchnet` bridge and is not published to the host. This change does not free a host port occupied by an unrelated service, nor does it fix an adapter trying to bind the same port twice inside its own container. To check for stale benchmark containers, run:

```sh
docker ps -a --filter label=benchplatform.sut=1 --filter network=benchnet
```

Stop the previous runner before upgrading. Extract the ZIP into a new directory, restore your `.env`, and rebuild with `docker compose --profile bench build runner` before rerunning. Do not run multiple checkouts against the same Docker network at once.

Verification: runner and Docker-helper Go test suites passed, including a regression test that forbids startup while another benchmark container remains. No Docker daemon was available for a live lifecycle test.
