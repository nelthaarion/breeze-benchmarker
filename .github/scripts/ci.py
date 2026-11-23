#!/usr/bin/env python3
"""Helpers for .github/workflows/verify-contribution.yml (standard library only).

  ci.py scope [--root DIR] [--max N] < changed-paths.txt
      Reads the files a pull request changed (one per line) and prints a JSON document:
        {"implementations": [{"kind","language","dir"}...], "platform_changed": bool, "platform_files": [...]}
      Exits 1 when the pull request mixes a new/changed implementation with platform-owned files, or touches
      more than --max implementations. Those need a separate review (see CODEOWNERS).

  ci.py hygiene [--root DIR] kind/language/dir ...
      Cheap structural checks on an implementation directory that the engine's own lint does not cover:
      no symlinks, no executables, no binary files, no hidden files, nothing outside the directory.
"""
import argparse, json, os, re, stat, sys

IMPL = re.compile(r'^(frameworks|orms)/([^/_][^/]*)/([^/_][^/]*)/')
PLATFORM = [
    re.compile(r'^(frameworks|orms)/[^/]+/_platform/'),
    re.compile(r'^orms/queries\.yaml$'),
    re.compile(r'^engine/'),
    re.compile(r'^db/'),
    re.compile(r'^docker-compose[^/]*\.ya?ml$'),
    re.compile(r'^Makefile$'),
    re.compile(r'^\.github/'),
]
KIND = {"frameworks": "framework", "orms": "orm"}
MAX_BYTES = 256 * 1024


def scope(paths, root, limit):
    impls, platform = {}, []
    for p in paths:
        p = p.strip().lstrip('./')
        if not p:
            continue
        if any(rx.search(p) for rx in PLATFORM):
            platform.append(p)
            continue
        m = IMPL.match(p)
        if m and os.path.isdir(os.path.join(root, m.group(1), m.group(2), m.group(3))):  # deleted ones need no run
            impls[(m.group(1), m.group(2), m.group(3))] = {"kind": KIND[m.group(1)], "language": m.group(2), "dir": m.group(3)}
    out = {"implementations": sorted(impls.values(), key=lambda i: (i["kind"], i["language"], i["dir"])),
           "platform_changed": bool(platform), "platform_files": sorted(set(platform))}
    errors = []
    if out["implementations"] and platform:
        errors.append("This pull request changes an implementation AND platform-owned files (" + ", ".join(sorted(set(platform))[:5]) +
                      "). Code that has to obey the rules must not change the rules in the same pull request: "
                      "send the platform change separately, for maintainer review.")
    if len(out["implementations"]) > limit:
        errors.append(f"{len(out['implementations'])} implementations changed; the limit per pull request is {limit}. Please split it.")
    return out, errors


def hygiene(targets, root):
    problems = []
    for t in targets:
        kind, language, d = t.split('/')
        base = os.path.join(root, 'frameworks' if kind == 'framework' else 'orms', language, d)
        real_base = os.path.realpath(base)
        if not os.path.isdir(base):
            problems.append(f"{t}: directory not found")
            continue
        for dirpath, dirnames, filenames in os.walk(base):
            for name in dirnames + filenames:
                full = os.path.join(dirpath, name)
                rel = os.path.relpath(full, base)
                if name.startswith('.'):
                    problems.append(f"{t}/{rel}: hidden files are not allowed")
                if os.path.islink(full):
                    problems.append(f"{t}/{rel}: symbolic links are not allowed")
                    continue
                if not os.path.realpath(full).startswith(real_base + os.sep) and os.path.realpath(full) != real_base:
                    problems.append(f"{t}/{rel}: resolves outside the implementation directory")
            for name in filenames:
                full = os.path.join(dirpath, name)
                if os.path.islink(full):
                    continue
                rel = os.path.relpath(full, base)
                st = os.stat(full)
                if st.st_mode & (stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH):
                    problems.append(f"{t}/{rel}: executable files are not allowed")
                if st.st_size > MAX_BYTES:
                    problems.append(f"{t}/{rel}: {st.st_size} bytes exceeds {MAX_BYTES}")
                with open(full, 'rb') as f:
                    if b'\0' in f.read(8192):
                        problems.append(f"{t}/{rel}: binary files are not allowed")
    return problems


def main():
    ap = argparse.ArgumentParser()
    sub = ap.add_subparsers(dest='cmd', required=True)
    s = sub.add_parser('scope'); s.add_argument('--root', default='.'); s.add_argument('--max', type=int, default=6)
    h = sub.add_parser('hygiene'); h.add_argument('--root', default='.'); h.add_argument('targets', nargs='+')
    a = ap.parse_args()
    if a.cmd == 'scope':
        out, errors = scope(sys.stdin.read().splitlines(), a.root, a.max)
        print(json.dumps(out))
        for e in errors:
            print(f"::error::{e}", file=sys.stderr)
        return 1 if errors else 0
    problems = hygiene(a.targets, a.root)
    for p in problems:
        print(f"::error::{p}", file=sys.stderr)
    if not problems:
        print("hygiene ok:", ", ".join(a.targets))
    return 1 if problems else 0


if __name__ == '__main__':
    sys.exit(main())
