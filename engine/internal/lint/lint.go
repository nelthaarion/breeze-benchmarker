// Package lint is a static tripwire for implementations. The rules come from the platform-owned
// language kit, so a contributor cannot loosen them. Lint is one layer among several (runtime
// audits, DB-side verification, resource isolation); it catches the obvious and documents intent.
package lint

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"benchplatform/internal/config"
	"benchplatform/internal/model"
)

func matchAny(globs []string, name string) bool {
	for _, g := range globs {
		if ok, _ := filepath.Match(g, name); ok {
			return true
		}
	}
	return false
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// Check inspects one implementation directory against its language kit.
func Check(kit *config.Kit, dir string) model.LintResult {
	res := model.LintResult{OK: true}
	fail := func(f string, a ...any) {
		res.OK = false
		res.Violations = append(res.Violations, fmt.Sprintf(f, a...))
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		fail("cannot read directory: %v", err)
		return res
	}
	type source struct{ name, text string }
	var sources []source
	contents := map[string]string{}

	for _, e := range entries {
		name := e.Name()
		switch {
		case e.Type()&os.ModeSymlink != 0:
			fail("%s: symlinks are not allowed", name)
			continue
		case e.IsDir():
			fail("%s/: sub-directories are not allowed (flat layout)", name)
			continue
		}
		res.Files++
		if matchAny(kit.ReservedFiles, name) {
			fail("%s: this file name is reserved for the platform", name)
			continue
		}
		if !matchAny(kit.AllowedFiles, name) {
			fail("%s: file type not allowed (allowed: %s)", name, strings.Join(kit.AllowedFiles, " "))
			continue
		}
		info, err := e.Info()
		if err != nil {
			fail("%s: %v", name, err)
			continue
		}
		res.Bytes += info.Size()
		if info.Size() > kit.MaxFileBytes {
			fail("%s: %d bytes exceeds the %d byte limit", name, info.Size(), kit.MaxFileBytes)
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			fail("%s: %v", name, err)
			continue
		}
		if bytes.IndexByte(data, 0) >= 0 {
			fail("%s: binary content is not allowed", name)
			continue
		}
		contents[name] = string(data)
		if matchAny(kit.SourceGlobs, name) {
			sources = append(sources, source{name, string(data)})
		}
	}
	if res.Files > kit.MaxFiles {
		fail("%d files exceed the limit of %d", res.Files, kit.MaxFiles)
	}
	if res.Bytes > kit.MaxTotalBytes {
		fail("%d bytes exceed the total limit of %d", res.Bytes, kit.MaxTotalBytes)
	}
	for _, f := range kit.RequiredFiles {
		if _, ok := contents[f]; !ok {
			fail("%s: required file is missing", f)
		}
	}

	// forbidden code
	for _, rule := range kit.Forbidden {
		re, err := regexp.Compile(rule.Pattern)
		if err != nil {
			continue
		}
		hits := 0
		for _, s := range sources {
			for i, line := range strings.Split(s.text, "\n") {
				if re.MatchString(line) && hits < 5 {
					hits++
					fail("%s:%d: %s", s.name, i+1, rule.Message)
				}
			}
		}
	}

	// environment access: only the variables the platform documents may be read
	for _, s := range sources {
		for _, p := range kit.EnvPatterns {
			re, err := regexp.Compile(p)
			if err != nil {
				continue
			}
			for _, m := range re.FindAllStringSubmatch(s.text, -1) {
				if len(m) > 1 && !contains(kit.AllowedEnv, m[1]) {
					fail("%s: reads environment variable %s (allowed: %s)", s.name, m[1], strings.Join(kit.AllowedEnv, ", "))
				}
			}
		}
		for _, p := range kit.DynamicEnv {
			if re, err := regexp.Compile(p); err == nil && re.MatchString(s.text) {
				fail("%s: dynamic environment access is not allowed", s.name)
			}
		}
	}

	// required code shape
	var all strings.Builder
	for _, s := range sources {
		all.WriteString(s.text)
		all.WriteByte('\n')
	}
	for _, p := range kit.RequiredSymbols {
		if re, err := regexp.Compile(p); err == nil && !re.MatchString(all.String()) {
			fail("no source file matches the required pattern %s", p)
		}
	}
	for _, fr := range kit.FileRules {
		if text, ok := contents[fr.File]; ok {
			if re, err := regexp.Compile(fr.Pattern); err == nil && !re.MatchString(text) {
				fail("%s: %s", fr.File, fr.Message)
			}
		}
	}
	return res
}
