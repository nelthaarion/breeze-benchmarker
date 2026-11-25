// Package config discovers implementations on disk.
//
//	frameworks/<language>/_platform/   platform-owned build kit for the language (Dockerfile, rules)
//	frameworks/<language>/<name>/      one framework: benchmark.yaml + the route handlers
//	orms/<language>/_platform/         platform-owned kit incl. the shared HTTP harness
//	orms/<language>/<name>/            one ORM: benchmark.yaml + the data-access code
//
// Directories starting with "_" or "." are reserved for the platform and never benchmarked.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"

	"benchplatform/internal/spec"
)

const (
	KindFramework = "framework"
	KindORM       = "orm"
)

type Rule struct {
	Pattern string `yaml:"pattern" json:"pattern"`
	Message string `yaml:"message" json:"message"`
}

type FileRule struct {
	File    string `yaml:"file" json:"file"`
	Pattern string `yaml:"pattern" json:"pattern"`
	Message string `yaml:"message" json:"message"`
}

// Kit is <root>/<language>/_platform/language.yaml. It is owned by the platform maintainers:
// it fixes how every implementation of that language is built, run and linted.
type Kit struct {
	ID              string     `yaml:"id" json:"id"`
	Name            string     `yaml:"name" json:"name"`
	Dockerfile      string     `yaml:"dockerfile" json:"dockerfile"`
	AllowedFiles    []string   `yaml:"allowed_files" json:"allowed_files"` // globs on base names; flat layout only
	RequiredFiles   []string   `yaml:"required_files" json:"required_files"`
	RequiredSymbols []string   `yaml:"required_symbols" json:"required_symbols"` // regexes that must match somewhere in the sources
	ReservedFiles   []string   `yaml:"reserved_files" json:"reserved_files"`     // names the platform injects itself
	SourceGlobs     []string   `yaml:"source_globs" json:"source_globs"`         // files scanned for forbidden code
	MaxFiles        int        `yaml:"max_files" json:"max_files"`
	MaxFileBytes    int64      `yaml:"max_file_bytes" json:"max_file_bytes"`
	MaxTotalBytes   int64      `yaml:"max_total_bytes" json:"max_total_bytes"`
	Forbidden       []Rule     `yaml:"forbidden" json:"forbidden"`
	FileRules       []FileRule `yaml:"file_rules" json:"file_rules"` // pattern that MUST match in the given file
	EnvPatterns     []string   `yaml:"env_patterns" json:"env_patterns"`
	DynamicEnv      []string   `yaml:"dynamic_env" json:"dynamic_env"`
	AllowedEnv      []string   `yaml:"allowed_env" json:"allowed_env"`
	Dir             string     `yaml:"-" json:"-"` // the _platform directory
}

// Manifest is <implementation>/benchmark.yaml. Deliberately tiny: an implementation only
// contains routes, so there is nothing else to configure (no ports, env, commands, health paths).
type Manifest struct {
	SchemaVersion int      `yaml:"schema_version" json:"schema_version"`
	Name          string   `yaml:"name" json:"name"`
	Version       string   `yaml:"version" json:"version"`
	Website       string   `yaml:"website" json:"website,omitempty"`
	Description   string   `yaml:"description" json:"description,omitempty"`
	Notes         string   `yaml:"notes" json:"notes,omitempty"`
	RawSQL        []string `yaml:"raw_sql" json:"raw_sql,omitempty"` // ORM only: endpoints executed through raw SQL
}

type Implementation struct {
	Kind     string   `json:"kind"`
	Language string   `json:"language"`
	Dir      string   `json:"dir"`
	ID       string   `json:"id"` // <language>-<dir>
	Path     string   `json:"-"`
	Kit      *Kit     `json:"-"`
	Manifest Manifest `json:"manifest"`
}

type Invalid struct {
	Kind  string `json:"kind"`
	Path  string `json:"path"`
	Error string `json:"error"`
}

var (
	nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,30}$`)
	langRe = regexp.MustCompile(`^[a-z0-9]{1,16}$`)
)

func strictDecode(data []byte, v any) error {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(v); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("file is empty")
		}
		return err
	}
	return nil
}

// LoadKit reads and validates <langDir>/_platform/language.yaml.
func LoadKit(langDir string) (*Kit, error) {
	dir := filepath.Join(langDir, "_platform")
	data, err := os.ReadFile(filepath.Join(dir, "language.yaml"))
	if err != nil {
		return nil, fmt.Errorf("missing platform kit: %w", err)
	}
	var k Kit
	if err := strictDecode(data, &k); err != nil {
		return nil, fmt.Errorf("language.yaml: %w", err)
	}
	k.Dir = dir
	if k.Dockerfile == "" {
		k.Dockerfile = "Dockerfile"
	}
	if k.MaxFiles == 0 {
		k.MaxFiles = 20
	}
	if k.MaxFileBytes == 0 {
		k.MaxFileBytes = 256 << 10
	}
	if k.MaxTotalBytes == 0 {
		k.MaxTotalBytes = 1 << 20
	}
	var errs []string
	if k.ID != filepath.Base(langDir) {
		errs = append(errs, fmt.Sprintf("id %q must equal the directory name %q", k.ID, filepath.Base(langDir)))
	}
	if len(k.AllowedFiles) == 0 {
		errs = append(errs, "allowed_files is empty")
	}
	if _, err := os.Stat(filepath.Join(dir, k.Dockerfile)); err != nil {
		errs = append(errs, "Dockerfile not found in _platform")
	}
	var patterns []string
	for _, r := range k.Forbidden {
		patterns = append(patterns, r.Pattern)
	}
	for _, r := range k.FileRules {
		patterns = append(patterns, r.Pattern)
	}
	patterns = append(patterns, k.EnvPatterns...)
	patterns = append(patterns, k.DynamicEnv...)
	patterns = append(patterns, k.RequiredSymbols...)
	for _, p := range patterns {
		if _, err := regexp.Compile(p); err != nil {
			errs = append(errs, fmt.Sprintf("bad regex %q: %v", p, err))
		}
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "; "))
	}
	return &k, nil
}

// LoadImplementation reads and validates one implementation directory.
func LoadImplementation(kind, language, dir string, kit *Kit) (*Implementation, error) {
	path := filepath.Join(filepath.Dir(kit.Dir), dir)
	data, err := os.ReadFile(filepath.Join(path, "benchmark.yaml"))
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := strictDecode(data, &m); err != nil {
		return nil, fmt.Errorf("benchmark.yaml: %w", err)
	}
	var errs []string
	if m.SchemaVersion == 0 {
		m.SchemaVersion = 1
	}
	if m.SchemaVersion != 1 {
		errs = append(errs, "schema_version must be 1")
	}
	if strings.TrimSpace(m.Name) == "" {
		errs = append(errs, "name is required")
	}
	if m.Version == "" {
		m.Version = "n/a"
	}
	if !nameRe.MatchString(dir) {
		errs = append(errs, fmt.Sprintf("directory name %q must match %s", dir, nameRe))
	}
	if kind == KindFramework && len(m.RawSQL) > 0 {
		errs = append(errs, "raw_sql only applies to ORMs")
	}
	for _, id := range m.RawSQL {
		if !spec.ValidID(id) || !strings.HasPrefix(id, "orm_") {
			errs = append(errs, fmt.Sprintf("raw_sql: %q is not an ORM endpoint id", id))
		}
	}
	if len(errs) > 0 {
		return nil, errors.New(strings.Join(errs, "; "))
	}
	return &Implementation{Kind: kind, Language: language, Dir: dir, ID: language + "-" + dir, Path: path, Kit: kit, Manifest: m}, nil
}

// Registry discovers implementations; it rescans cheaply so new directories appear without a restart.
type Registry struct {
	roots   map[string]string // kind -> root directory
	mu      sync.RWMutex
	impls   []*Implementation
	invalid []Invalid
}

func NewRegistry(frameworksRoot, ormsRoot string) *Registry {
	return &Registry{roots: map[string]string{KindFramework: frameworksRoot, KindORM: ormsRoot}}
}

func reserved(name string) bool { return strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") }

func (r *Registry) Scan() error {
	var impls []*Implementation
	var invalid []Invalid
	for _, kind := range []string{KindFramework, KindORM} {
		root := r.roots[kind]
		langs, err := os.ReadDir(root)
		if err != nil {
			invalid = append(invalid, Invalid{kind, root, err.Error()})
			continue
		}
		seen := map[string]bool{}
		for _, l := range langs {
			if !l.IsDir() || reserved(l.Name()) {
				continue
			}
			langDir := filepath.Join(root, l.Name())
			if !langRe.MatchString(l.Name()) {
				invalid = append(invalid, Invalid{kind, langDir, "language directory must match " + langRe.String()})
				continue
			}
			kit, err := LoadKit(langDir)
			if err != nil {
				invalid = append(invalid, Invalid{kind, langDir, err.Error()})
				continue
			}
			subs, _ := os.ReadDir(langDir)
			for _, s := range subs {
				if !s.IsDir() || reserved(s.Name()) {
					continue
				}
				// An explicit disabled sibling takes precedence over an active copy
				// left behind when a release ZIP is extracted over an older checkout.
				if marker, err := os.Stat(filepath.Join(langDir, "_disabled-"+s.Name(), "DISABLED.md")); err == nil && marker.Mode().IsRegular() {
					continue
				}
				if _, err := os.Stat(filepath.Join(langDir, s.Name(), "benchmark.yaml")); err != nil {
					invalid = append(invalid, Invalid{kind, filepath.Join(langDir, s.Name()), "benchmark.yaml missing"})
					continue
				}
				impl, err := LoadImplementation(kind, l.Name(), s.Name(), kit)
				if err != nil {
					invalid = append(invalid, Invalid{kind, filepath.Join(langDir, s.Name()), err.Error()})
					continue
				}
				if seen[impl.ID] {
					invalid = append(invalid, Invalid{kind, impl.Path, "duplicate id " + impl.ID})
					continue
				}
				seen[impl.ID] = true
				impls = append(impls, impl)
			}
		}
	}
	sort.Slice(impls, func(i, j int) bool {
		if impls[i].Kind != impls[j].Kind {
			return impls[i].Kind < impls[j].Kind
		}
		return impls[i].ID < impls[j].ID
	})
	r.mu.Lock()
	r.impls, r.invalid = impls, invalid
	r.mu.Unlock()
	return nil
}

// List returns the implementations of a kind ("" = all), sorted by id.
func (r *Registry) List(kind string) []*Implementation {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []*Implementation
	for _, i := range r.impls {
		if kind == "" || i.Kind == kind {
			out = append(out, i)
		}
	}
	return out
}

func (r *Registry) Get(kind, id string) (*Implementation, bool) {
	for _, i := range r.List(kind) {
		if i.ID == id {
			return i, true
		}
	}
	return nil, false
}

func (r *Registry) Invalid() []Invalid {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return append([]Invalid(nil), r.invalid...)
}

// Languages returns the distinct languages that have at least one valid implementation.
func (r *Registry) Languages(kind string) []string {
	set := map[string]bool{}
	for _, i := range r.List(kind) {
		set[i.Language] = true
	}
	out := make([]string, 0, len(set))
	for l := range set {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

// Root returns the directory of a kind.
func (r *Registry) Root(kind string) string { return r.roots[kind] }
