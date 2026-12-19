package store

import (
	"encoding/json"
	"fmt"
	"sync"

	"exposure/internal/version"
)

// An install is one distinct list of packages that scans have reported. Scans
// mostly repeat themselves, so each list is kept once and shared.
type install struct {
	index    int // its position in installs.all
	packages map[version.Package]version.Version

	// via is worked out when first read. It cannot change afterwards: a list
	// holds released versions only, and a release's requirements are fixed.
	viaOnce sync.Once
	via     map[version.Package][]string
}

// installs holds every list scanned since the reset, in the order first seen,
// and each as an export writes it.
type installs struct {
	all    []*install
	byText map[string]*install
	log    blockLog
	parsed map[installed]version.Version // shares what equal texts parse to
}

// installed is one entry of a list: ecosystem, package and version as written.
type installed [3]string

func newInstalls() installs {
	return installs{byText: map[string]*install{}, parsed: map[installed]version.Version{}}
}

// intern returns the install of a scan's packages, which were validated.
func (t *installs) intern(packages []Package) *install {
	byPackage := make(map[version.Package]string, len(packages))
	for _, p := range packages {
		byPackage[packageID(p.Ecosystem, p.Package)] = p.Version
	}
	entries := make([]installed, 0, len(packages))
	for _, id := range sortedPackages(byPackage) {
		entries = append(entries, installed{string(id.Ecosystem), id.Name, byPackage[id]})
	}
	data, err := json.Marshal(entries)
	if err != nil {
		panic(fmt.Sprintf("store: a package list cannot be encoded: %v", err))
	}
	if known, ok := t.byText[string(data)]; ok {
		return known
	}
	t.log.append(data)
	return t.add(string(data), entries)
}

func (t *installs) add(text string, entries []installed) *install {
	in := &install{index: len(t.all), packages: make(map[version.Package]version.Version, len(entries))}
	for _, e := range entries {
		id := packageID(e[0], e[1])
		v, ok := t.parsed[installed{e[0], "", e[2]}]
		if !ok {
			v = mustParse(id.Ecosystem, e[2])
			t.parsed[installed{e[0], "", e[2]}] = v
		}
		in.packages[id] = v
	}
	t.all = append(t.all, in)
	t.byText[text] = in
	return in
}

// load adds the lists of one block of an export.
func (t *installs) load(block string) error {
	values, err := unpack(block)
	if err != nil {
		return err
	}
	for _, data := range values {
		var entries []installed
		if err := json.Unmarshal(data, &entries); err != nil {
			return err
		}
		t.add(string(data), entries)
	}
	t.log.blocks = append(t.log.blocks, block)
	return nil
}

// viaOf names, for each package of the install, the top-level packages that
// reach it by following requirements between the install's packages. A package
// is top-level when no other of them requires it. Whether a requirement's range
// holds does not matter.
func (s *State) viaOf(in *install) map[version.Package][]string {
	in.viaOnce.Do(func() {
		requires := map[version.Package][]version.Package{}
		required := map[version.Package]bool{}
		for id, v := range in.packages {
			release, ok := s.releases[id][v.Key()]
			if !ok {
				continue
			}
			for _, q := range release.requires {
				if _, runs := in.packages[q.pkg]; runs {
					requires[id] = append(requires[id], q.pkg)
					required[q.pkg] = true
				}
			}
		}
		in.via = make(map[version.Package][]string, len(in.packages))
		// In package order, so that each list of names comes out in it.
		for _, top := range sortedPackages(in.packages) {
			if required[top] {
				continue
			}
			reached := map[version.Package]bool{top: true}
			for queue := []version.Package{top}; len(queue) > 0; queue = queue[1:] {
				id := queue[0]
				in.via[id] = append(in.via[id], top.Name)
				for _, next := range requires[id] {
					if !reached[next] {
						reached[next] = true
						queue = append(queue, next)
					}
				}
			}
		}
	})
	return in.via
}
