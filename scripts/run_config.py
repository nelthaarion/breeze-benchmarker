#!/usr/bin/env python3
"""Build a bench run configuration JSON for the network coordinator.

Usage:
    run_config.py partial [key=value ...]
    run_config.py full [key=value ...]
    run_config.py single <frameworks/lang/name|orms/lang/name> [key=value ...]

A value is parsed as JSON when it is valid JSON (so `connections=[128,256]` and
`frameworks=["go-gin"]` work); otherwise it is sent as a string. Unknown keys are rejected by the
coordinator, which uses Go's DisallowUnknownFields decoder.
"""
import json
import os
import sys


def resolve_target(root: str, target: str) -> tuple[str, str]:
    path = os.path.abspath(os.path.join(root, target))
    for suite, base in (("framework", os.path.join(root, "frameworks")), ("orm", os.path.join(root, "orms"))):
        base = os.path.abspath(base)
        if path == base or not path.startswith(base + os.sep):
            continue
        rel = os.path.relpath(path, base)
        parts = rel.split(os.sep)
        if len(parts) != 2:
            raise SystemExit(f"target must be exactly {suite}s/<language>/<name>: {target}")
        language, name = parts
        if language.startswith("_") or name.startswith("_"):
            raise SystemExit(f"target may not be a reserved directory: {target}")
        return suite, f"{language}-{name}"
    raise SystemExit(f"target must live under frameworks/ or orms/: {target}")


def parse_value(raw: str):
    try:
        return json.loads(raw)
    except json.JSONDecodeError:
        return raw


def main() -> None:
    if len(sys.argv) < 2:
        raise SystemExit("usage: run_config.py partial|full|single [target] [key=value ...]")
    mode = sys.argv[1]
    args = sys.argv[2:]
    if mode not in ("partial", "full", "single"):
        raise SystemExit(f"mode must be partial, full or single, got {mode!r}")

    cfg = {"mode": "partial" if mode == "single" else mode}
    if mode == "single":
        if not args:
            raise SystemExit("single needs a target: frameworks/go/breeze or orms/go/gorm")
        suite, impl = resolve_target(os.getcwd(), args[0])
        cfg["suites"] = [suite]
        cfg["frameworks" if suite == "framework" else "orms"] = [impl]
        cfg["inherit_settings"] = True
        args = args[1:]

    for arg in args:
        if arg == "--config":
            raise SystemExit("--config must be followed by a file path")
        if arg.startswith("--config="):
            path = arg.split("=", 1)[1]
            with open(path, encoding="utf-8") as f:
                cfg.update(json.load(f))
            continue
        if "=" not in arg:
            raise SystemExit(f"expected key=value, got {arg!r}")
        key, raw = arg.split("=", 1)
        cfg[key] = parse_value(raw)

    json.dump(cfg, sys.stdout)
    print()


if __name__ == "__main__":
    main()
