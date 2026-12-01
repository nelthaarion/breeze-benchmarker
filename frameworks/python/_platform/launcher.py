#!/usr/bin/env python3
"""PLATFORM-OWNED (injected as zz_launcher.py).

Starts the contributor's server.py once per usable CPU, so a Python framework uses the whole
machine exactly like a Go or Rust server does. The contributor only writes handlers:

    server.py must expose exactly one of
        app          an ASGI application   -> uvicorn --workers N server:app
        application  a WSGI application     -> gunicorn --workers N server:application

Contributors may not spawn workers themselves (see language.yaml); the platform does it once,
identically, for everyone.
"""
import os
import sys

PER_WORKER_BYTES = 120 * 1024 * 1024  # every worker needs interpreter + framework memory of its own


def worker_count():
    cpus = os.process_cpu_count() if hasattr(os, "process_cpu_count") else os.cpu_count() or 1
    # Bound workers by the container's memory limit when one is set (cgroup v2).
    try:
        with open("/sys/fs/cgroup/memory.max") as f:
            limit = int(f.read().strip())
        if limit > 0:
            by_memory = limit // PER_WORKER_BYTES
            return max(1, min(cpus, by_memory))
    except OSError:
        pass
    return max(1, cpus)


def main():
    port = os.environ.get("PORT", "8080")
    workers = str(worker_count())
    # The app module lives in the working directory; make that importable for both servers.
    sys.path.insert(0, os.getcwd())

    import server  # noqa: F401  (validates the contribution before the server is replaced)

    if hasattr(server, "app"):
        # A crashed worker is a failed benchmark: uvicorn --workers already exits non-zero.
        os.execvp("uvicorn", ["uvicorn", "--host", "0.0.0.0", "--port", port,
                              "--workers", workers, "--no-access-log", "server:app"])
    if hasattr(server, "application"):
        os.execvp("gunicorn", ["gunicorn", "--bind", f"0.0.0.0:{port}",
                               "--workers", workers, "server:application"])
    raise SystemExit("server.py must expose either `app` (ASGI) or `application` (WSGI)")


if __name__ == "__main__":
    main()
