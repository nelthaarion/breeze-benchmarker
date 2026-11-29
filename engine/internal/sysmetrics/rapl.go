package sysmetrics

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// RAPL reads Intel/AMD energy counters from the powercap sysfs interface.
//
// The counters are a property of the hardware, not of a process: one `package-N` domain covers an
// entire physical CPU package, including every process on it, the kernel, interrupt handling and the
// package's idle draw. The platform therefore treats the sum over the package domains as the
// measurement ("DUT CPU package energy") and never as "the energy of an application".
//
// Domain tree. powercap exposes a two-level tree:
//
//	intel-rapl:0        name=package-0   one physical CPU package
//	intel-rapl:0:0      name=core        contained in package-0
//	intel-rapl:0:1      name=dram        contained in package-0
//	intel-rapl:1        name=package-1   second physical CPU package
//	intel-rapl:1        name=psys        (on client parts) the whole SoC: a SUPERSET of the packages
//	intel-rapl-mmio:0   name=package-0   the same physical counter through a second control type
//
// Only `package-*` domains are summed. Sub-domains are children of a package and summing them with
// their parent double-counts; `psys` contains the packages and summing it with them double-counts;
// a second control type reports the same joules twice. All of them are still read and preserved
// individually, because they are useful diagnostics - they are simply never added to the total.
type RAPL struct {
	domains []Domain
	counted []int // indices into domains that make up PackageJ
	origin  time.Time
}

// DomainRole says what a powercap domain is, and therefore whether it may be summed.
type DomainRole string

const (
	// RolePackage is one physical CPU package. These, and only these, make up the primary measurement.
	RolePackage DomainRole = "package"
	// RoleSubdomain is a part of a package (core, uncore, dram, ...). Contained in its parent: never summed.
	RoleSubdomain DomainRole = "subdomain"
	// RolePlatform is `psys`, the whole SoC. A superset of the packages: never summed.
	RolePlatform DomainRole = "platform"
	// RoleDuplicate is the same physical counter exposed through a second control type (intel-rapl-mmio).
	RoleDuplicate DomainRole = "duplicate"
)

// Domain is one powercap energy domain.
type Domain struct {
	ID      string     `json:"id"`      // directory name, e.g. "intel-rapl:0:1"
	Name    string     `json:"name"`    // contents of its name file, e.g. "package-0", "dram", "psys"
	Key     string     `json:"key"`     // stable reporting key, e.g. "package-0", "package-0/dram"
	Role    DomainRole `json:"role"`    //
	Parent  string     `json:"parent,omitempty"`
	Package int        `json:"package"` // index of the owning physical package, -1 when unknown
	MaxUJ   uint64     `json:"max_energy_range_uj"`
	Counted bool       `json:"counted"` // part of the package-energy total
	Path    string     `json:"path"`
}

// Reading is one simultaneous read of every domain, with the monotonic instant it was taken at.
type Reading struct {
	Wall    time.Time     `json:"wall"`
	Mono    time.Duration `json:"mono"` // monotonic offset from the RAPL handle's origin
	UJ      []uint64      `json:"uj"`   // one per domain, in RAPL.Domains() order
	Missing []string      `json:"missing,omitempty"`
}

// Delta is the energy between two readings.
type Delta struct {
	Seconds    float64            `json:"seconds"`
	PackageJ   float64            `json:"package_energy_j"` // THE measurement: sum over physical packages
	Packages   int                `json:"packages"`
	PerDomainJ map[string]float64 `json:"per_domain_j"` // every readable domain, including the ones not summed
	Wrapped    []string           `json:"wrapped,omitempty"`
	PlatformJ  float64            `json:"platform_energy_j,omitempty"` // psys, when present; never part of PackageJ
	HasPlatform bool              `json:"has_platform,omitempty"`
}

func readUint(path string) (uint64, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
}

func readName(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, "name"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// packageIndex extracts N from "package-N"; -1 when the name is not a package.
func packageIndex(name string) int {
	rest, ok := strings.CutPrefix(name, "package-")
	if !ok {
		return -1
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return -1
	}
	return n
}

// controlType is the part of a domain id before the first colon ("intel-rapl", "intel-rapl-mmio").
func controlType(id string) string {
	ct, _, _ := strings.Cut(id, ":")
	return ct
}

// expectedPhysicalPackageIDs reads the kernel's topology view. A partial set of RAPL package
// domains must never be accepted as the energy of the whole CPU: missing a socket would make the
// reported joules look artificially low.
func expectedPhysicalPackageIDs() (map[int]struct{}, error) {
	files, err := filepath.Glob("/sys/devices/system/cpu/cpu[0-9]*/topology/physical_package_id")
	if err != nil {
		return nil, err
	}
	ids := make(map[int]struct{})
	for _, path := range files {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read CPU package topology %s: %w", path, err)
		}
		id, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || id < 0 {
			return nil, fmt.Errorf("invalid physical_package_id in %s", path)
		}
		ids[id] = struct{}{}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("no physical_package_id values found under /sys/devices/system/cpu")
	}
	return ids, nil
}

// parentID is the id of the containing domain ("" for a top-level domain).
func parentID(id string) string {
	if i := strings.LastIndexByte(id, ':'); i >= 0 && strings.Count(id, ":") > 1 {
		return id[:i]
	}
	return ""
}

// OpenRAPL discovers the energy domains under root (normally /sys/class/powercap).
// It returns (nil, reason) when no usable physical package counter can be read, so the caller can
// report *why* energy is unavailable instead of silently producing zeros.
func OpenRAPL(root string) (*RAPL, string) {
	var matches []string
	for _, pattern := range []string{"intel-rapl:*", "intel-rapl-mmio:*"} {
		m, _ := filepath.Glob(filepath.Join(root, pattern))
		matches = append(matches, m...)
	}
	sort.Strings(matches)
	if len(matches) == 0 {
		return nil, "no RAPL domains found under " + root + ": energy needs a native Linux host " +
			"(not Docker Desktop, WSL2 or most VMs) with Intel or AMD RAPL exposed through powercap"
	}

	r := &RAPL{origin: time.Now()}
	var problems []string
	seenPackage := map[string]string{} // package name -> control type that already claims it
	namesByID := map[string]string{}
	for _, dir := range matches {
		namesByID[filepath.Base(dir)] = readName(dir)
	}

	for _, dir := range matches {
		id := filepath.Base(dir)
		name := namesByID[id]
		if name == "" {
			name = id
		}
		d := Domain{ID: id, Name: name, Parent: parentID(id), Package: -1, Path: filepath.Join(dir, "energy_uj")}

		switch {
		case d.Parent != "":
			d.Role = RoleSubdomain
			d.Package = packageIndex(namesByID[d.Parent])
			d.Key = namesByID[d.Parent] + "/" + name
			if namesByID[d.Parent] == "" {
				d.Key = d.Parent + "/" + name
			}
		case name == "psys":
			d.Role, d.Key = RolePlatform, "psys"
		case packageIndex(name) >= 0:
			if ct, dup := seenPackage[name]; dup {
				// The same physical package through a second control type: reading both and adding
				// them would count the package's joules twice.
				d.Role, d.Key = RoleDuplicate, name+"#"+controlType(id)
				_ = ct
			} else {
				seenPackage[name] = controlType(id)
				d.Role, d.Key, d.Package = RolePackage, name, packageIndex(name)
			}
		default:
			// An unknown top-level domain (some platforms expose e.g. "psys-1"). Preserve it, never sum it.
			d.Role, d.Key = RolePlatform, name
		}

		if _, err := readUint(d.Path); err != nil {
			problems = append(problems, fmt.Sprintf("%s (%s): %v", id, name, err))
			// Do not reserve this package name for an unreadable control interface: the same
			// package may still be readable through intel-rapl or intel-rapl-mmio.
			if d.Role == RolePackage {
				delete(seenPackage, name)
			}
			continue
		}
		maxUJ, err := readUint(filepath.Join(dir, "max_energy_range_uj"))
		if err != nil || maxUJ == 0 {
			if d.Role == RolePackage {
				// Without the wrap point a wrap cannot be reconstructed and would silently be
				// reported as zero joules. Refuse the domain instead.
				problems = append(problems, fmt.Sprintf("%s (%s): max_energy_range_uj unreadable or zero: %v", id, name, err))
				delete(seenPackage, name)
				continue
			}
		}
		d.MaxUJ = maxUJ
		d.Counted = d.Role == RolePackage
		r.domains = append(r.domains, d)
	}

	for i, d := range r.domains {
		if d.Counted {
			r.counted = append(r.counted, i)
		}
	}
	// Unit tests and synthetic fixtures use a temporary root. On the real powercap tree, compare
	// the discovered package IDs with Linux CPU topology and refuse partial socket coverage.
	if filepath.Clean(root) == filepath.Clean("/sys/class/powercap") && len(r.counted) > 0 {
		expected, err := expectedPhysicalPackageIDs()
		if err != nil {
			return nil, "cannot verify complete RAPL package coverage: " + err.Error()
		}
		found := make(map[int]struct{}, len(r.counted))
		for _, i := range r.counted {
			found[r.domains[i].Package] = struct{}{}
		}
		var missing []string
		for id := range expected {
			if _, ok := found[id]; !ok {
				missing = append(missing, fmt.Sprintf("package-%d", id))
			}
		}
		if len(missing) > 0 || len(found) != len(expected) {
			sort.Strings(missing)
			return nil, fmt.Sprintf("incomplete RAPL package coverage: found %d package counter(s), CPU topology reports %d package(s); missing %s",
				len(found), len(expected), strings.Join(missing, ", "))
		}
	}
	if len(r.counted) == 0 {
		reason := "no readable physical CPU package domain (package-N) under " + root
		if len(problems) > 0 {
			reason += ": " + strings.Join(problems, "; ")
		}
		if len(r.domains) > 0 {
			reason += " (found " + strconv.Itoa(len(r.domains)) + " non-package domain(s); psys and sub-domains are never used as a package substitute)"
		}
		reason += " - since Linux 5.10 the counters are root-only, so the agent must run as root"
		return nil, reason
	}
	return r, ""
}

// Domains returns every discovered domain, counted or not, in read order.
func (r *RAPL) Domains() []Domain {
	out := make([]Domain, len(r.domains))
	copy(out, r.domains)
	return out
}

// Packages is the number of physical CPU packages the total covers.
func (r *RAPL) Packages() int { return len(r.counted) }

// Read samples every domain once. A failure on a counted (package) domain is an error: a missing
// package must never be silently dropped from the total, because that looks like "the CPU used less".
func (r *RAPL) Read() (Reading, error) {
	rd := Reading{Wall: time.Now(), Mono: time.Since(r.origin), UJ: make([]uint64, len(r.domains))}
	for i, d := range r.domains {
		v, err := readUint(d.Path)
		if err != nil {
			if d.Counted {
				return Reading{}, fmt.Errorf("RAPL package domain %s (%s) unreadable: %w", d.ID, d.Name, err)
			}
			rd.Missing = append(rd.Missing, d.Key)
			continue
		}
		rd.UJ[i] = v
	}
	return rd, nil
}

// elapsedUJ is the energy between two counter values of one domain, handling the counter's wrap-around.
func elapsedUJ(before, after, maxUJ uint64) (uint64, bool, error) {
	if after >= before {
		return after - before, false, nil
	}
	if maxUJ == 0 {
		return 0, true, fmt.Errorf("counter went backwards (%d -> %d) and max_energy_range_uj is unknown", before, after)
	}
	if before > maxUJ {
		return 0, true, fmt.Errorf("counter %d exceeds max_energy_range_uj %d", before, maxUJ)
	}
	return (maxUJ - before) + after, true, nil
}

// Delta converts two readings into energy. PackageJ sums the physical packages exactly once;
// every other domain is reported separately and never added in.
func (r *RAPL) Delta(before, after Reading) (Delta, error) {
	return DeltaOf(r.domains, before, after)
}

// DeltaOf is Delta for a domain list that was described elsewhere - in particular for readings that
// arrived from the measurement agent on the device under test, where the sysfs tree is not local.
func DeltaOf(domains []Domain, before, after Reading) (Delta, error) {
	if len(before.UJ) != len(domains) || len(after.UJ) != len(domains) {
		return Delta{}, fmt.Errorf("RAPL reading has %d/%d values, expected %d domains", len(before.UJ), len(after.UJ), len(domains))
	}
	d := Delta{Seconds: (after.Mono - before.Mono).Seconds(), PerDomainJ: map[string]float64{}}
	if d.Seconds <= 0 {
		d.Seconds = after.Wall.Sub(before.Wall).Seconds()
	}
	missing := map[string]bool{}
	for _, k := range before.Missing {
		missing[k] = true
	}
	for _, k := range after.Missing {
		missing[k] = true
	}
	for i, dom := range domains {
		if missing[dom.Key] {
			if dom.Counted {
				return Delta{}, fmt.Errorf("RAPL package domain %s was not readable in both readings", dom.Key)
			}
			continue
		}
		uj, wrapped, err := elapsedUJ(before.UJ[i], after.UJ[i], dom.MaxUJ)
		if err != nil {
			if dom.Counted {
				return Delta{}, fmt.Errorf("RAPL domain %s: %w", dom.Key, err)
			}
			continue
		}
		j := float64(uj) / 1e6
		d.PerDomainJ[dom.Key] = j
		if wrapped {
			d.Wrapped = append(d.Wrapped, dom.Key)
		}
		switch dom.Role {
		case RolePackage:
			d.PackageJ += j
			d.Packages++
		case RolePlatform:
			if dom.Key == "psys" {
				d.PlatformJ, d.HasPlatform = j, true
			}
		}
	}
	sort.Strings(d.Wrapped)
	return d, nil
}

// Joules is the package energy between two readings, or 0 with an error.
func (r *RAPL) Joules(before, after Reading) (float64, error) {
	d, err := r.Delta(before, after)
	if err != nil {
		return 0, err
	}
	return d.PackageJ, nil
}
