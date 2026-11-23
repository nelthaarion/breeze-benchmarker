// Package stage assembles the Docker build context for one implementation:
//
//	<ctx>/platform/    copy of the language kit (_platform): Dockerfile, harness, stats injector
//	<ctx>/app/         the contributor's files, filtered by the kit's allow-list
//	<ctx>/queries.json canonical SQL (ORMs only), converted from orms/queries.yaml
//
// The Dockerfile always comes from the kit, never from the contributor, so every implementation
// of a language is built, started and sandboxed identically.
package stage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"

	"benchplatform/internal/config"
)

type Staged struct {
	Dir           string // build context root (caller removes it)
	Dockerfile    string // absolute path of the kit's Dockerfile inside Dir
	SourceSHA256  string // digest of the contributor's files: ties every result to exact source
	CodeSHA256    string // the same without documentation (*.md): editing a README must not trigger a new measurement
	KitSHA256     string // digest of the language's _platform directory (Dockerfile, harness, lint rules)
	QueriesSHA256 string // digest of orms/queries.yaml (ORMs only)
}

// HashTree digests every file below root (relative path, size and content, in lexical order). A missing
// directory hashes like an empty one. It is how a stored result is tied to the exact platform files
// (kit, canonical SQL, database scripts) it was measured with.
func HashTree(root string) string {
	h := sha256.New()
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		data, rerr := os.ReadFile(p)
		if rerr != nil {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		fmt.Fprintf(h, "%s\x00%d\x00", filepath.ToSlash(rel), len(data))
		h.Write(data)
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func Stage(impl *config.Implementation, queriesYAML string) (*Staged, error) {
	ctx, err := os.MkdirTemp("", "bench-ctx-*")
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*Staged, error) { _ = os.RemoveAll(ctx); return nil, err }

	// 1) platform kit
	err = filepath.WalkDir(impl.Kit.Dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() == "language.yaml" {
			return err
		}
		rel, _ := filepath.Rel(impl.Kit.Dir, p)
		return copyFile(p, filepath.Join(ctx, "platform", rel))
	})
	if err != nil {
		return fail(err)
	}

	// 2) contributor files (flat, regular files, allow-listed names only)
	entries, err := os.ReadDir(impl.Path)
	if err != nil {
		return fail(err)
	}
	var names []string
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		ok := false
		for _, g := range impl.Kit.AllowedFiles {
			if m, _ := filepath.Match(g, e.Name()); m {
				ok = true
			}
		}
		if ok {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	h, hCode := sha256.New(), sha256.New()
	for _, n := range names {
		src := filepath.Join(impl.Path, n)
		if err := copyFile(src, filepath.Join(ctx, "app", n)); err != nil {
			return fail(err)
		}
		data, err := os.ReadFile(src)
		if err != nil {
			return fail(err)
		}
		fmt.Fprintf(h, "%s\x00%d\x00", n, len(data))
		h.Write(data)
		if filepath.Ext(n) != ".md" {
			fmt.Fprintf(hCode, "%s\x00%d\x00", n, len(data))
			hCode.Write(data)
		}
	}

	// 3) canonical queries for ORM harnesses
	var queriesSum string
	if impl.Kind == config.KindORM {
		raw, err := os.ReadFile(queriesYAML)
		if err != nil {
			return fail(err)
		}
		qs := sha256.Sum256(raw)
		queriesSum = hex.EncodeToString(qs[:])
		var doc map[string]any
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return fail(fmt.Errorf("queries.yaml: %w", err))
		}
		js, err := json.Marshal(doc)
		if err != nil {
			return fail(err)
		}
		if err := os.WriteFile(filepath.Join(ctx, "queries.json"), js, 0o644); err != nil {
			return fail(err)
		}
	}
	return &Staged{Dir: ctx, Dockerfile: filepath.Join(ctx, "platform", impl.Kit.Dockerfile), SourceSHA256: hex.EncodeToString(h.Sum(nil)), CodeSHA256: hex.EncodeToString(hCode.Sum(nil)),
		KitSHA256: HashTree(impl.Kit.Dir), QueriesSHA256: queriesSum}, nil
}
