package store

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"sync"

	"exposure/internal/version"
)

// An install is one distinct list of packages that scans have reported. Scans
// mostly repeat themselves, so each list is kept once and shared. There can be
// tens of thousands of them, so a list is only a slice of shared components.
type install struct {
	index int          // its position in installs.all
	parts []*component // in package order

	// via is worked out when first read, part for part. It cannot change
	// afterwards: a list holds released versions only, and a release's
	// requirements are fixed.
	viaOnce sync.Once
	via     [][]string
}

// component is a package at a version.
type component struct {
	pkg     version.Package
	version version.Version
	number  int // of the package
}

func (in *install) find(pkg version.Package) (int, bool) {
	return slices.BinarySearchFunc(in.parts, pkg, func(c *component, pkg version.Package) int {
		return c.pkg.Compare(pkg)
	})
}

// version returns the version of a package the list holds.
func (in *install) version(pkg version.Package) (version.Version, bool) {
	i, ok := in.find(pkg)
	if !ok {
		return version.Version{}, false
	}
	return in.parts[i].version, true
}

// packages returns the list as a map.
func (in *install) packages() map[version.Package]version.Version {
	packages := make(map[version.Package]version.Version, len(in.parts))
	for _, c := range in.parts {
		packages[c.pkg] = c.version
	}
	return packages
}

// installs holds every list scanned since the reset, in the order first seen,
// and each as an export writes it.
type installs struct {
	all        []*install
	bySum      map[[sha256.Size]byte]*install // by the sum of the encoded list
	log        blockLog
	components map[installed]*component
	// numbers counts the packages from 0, in the order first seen in a list or
	// an advisory, so that a package can be looked up without hashing its name.
	numbers map[version.Package]int
}

func (t *installs) number(pkg version.Package) int {
	n, ok := t.numbers[pkg]
	if !ok {
		n = len(t.numbers)
		t.numbers[pkg] = n
	}
	return n
}

// installed is one entry of a list: ecosystem, package and version as written.
type installed [3]string

func newInstalls() installs {
	return installs{bySum: map[[sha256.Size]byte]*install{}, components: map[installed]*component{}, numbers: map[version.Package]int{}}
}

// intern returns the install of a scan's packages, which were validated.
func (t *installs) intern(packages []Package) *install {
	entries := make([]installed, len(packages))
	for i, p := range packages {
		entries[i] = installed{string(packageID(p.Ecosystem, p.Package).Ecosystem), p.Package, p.Version}
	}
	slices.SortFunc(entries, func(a, b installed) int {
		return packageID(a[0], a[1]).Compare(packageID(b[0], b[1]))
	})
	data, err := json.Marshal(entries)
	if err != nil {
		panic(fmt.Sprintf("store: a package list cannot be encoded: %v", err))
	}
	if known, ok := t.bySum[sha256.Sum256(data)]; ok {
		return known
	}
	t.log.append(data)
	return t.add(data, entries)
}

func (t *installs) add(data []byte, entries []installed) *install {
	in := &install{index: len(t.all), parts: make([]*component, len(entries))}
	for i, e := range entries {
		c, ok := t.components[e]
		if !ok {
			id := packageID(e[0], e[1])
			c = &component{id, mustParse(id.Ecosystem, e[2]), t.number(id)}
			t.components[e] = c
		}
		in.parts[i] = c
	}
	t.all = append(t.all, in)
	t.bySum[sha256.Sum256(data)] = in
	return in
}

// listRead is one package list of an export, as written and as read.
type listRead struct {
	data    []byte
	entries []installed
}

// load adds the lists of an export's blocks.
func (t *installs) load(blocks []string) error {
	return eachBlock(blocks, readLists, func(block string, lists []listRead) {
		for _, list := range lists {
			t.add(list.data, list.entries)
		}
		t.log.blocks = append(t.log.blocks, block)
	})
}

func readLists(encoded [][]byte) ([]listRead, error) {
	lists := make([]listRead, len(encoded))
	for i, data := range encoded {
		lists[i].data = data
		if err := json.Unmarshal(data, &lists[i].entries); err != nil {
			return nil, err
		}
	}
	return lists, nil
}

// via names the top-level packages that reach a package of the install by
// following requirements between the install's packages; the package is one of
// them when nothing requires it. A package is top-level when no other requires
// it. Whether a requirement's range holds does not matter.
func (s *State) via(in *install, pkg version.Package) []string {
	in.viaOnce.Do(func() {
		requires := make([][]int, len(in.parts))
		required := make([]bool, len(in.parts))
		for i, c := range in.parts {
			release, ok := s.releases[c.pkg][c.version.Key()]
			if !ok {
				continue
			}
			for _, q := range release.requires {
				if j, runs := in.find(q.pkg); runs {
					requires[i] = append(requires[i], j)
					required[j] = true
				}
			}
		}
		in.via = make([][]string, len(in.parts))
		// In package order, so that each list of names comes out in it.
		reached := make([]int, len(in.parts)) // the last top that reached a part, plus one
		for top, c := range in.parts {
			if required[top] {
				continue
			}
			reached[top] = top + 1
			for queue := []int{top}; len(queue) > 0; queue = queue[1:] {
				i := queue[0]
				in.via[i] = append(in.via[i], c.pkg.Name)
				for _, next := range requires[i] {
					if reached[next] != top+1 {
						reached[next] = top + 1
						queue = append(queue, next)
					}
				}
			}
		}
	})
	i, _ := in.find(pkg)
	return in.via[i]
}
