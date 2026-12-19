package planner

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"exposure/internal/version"
)

// planted is one deployment of thirty packages that require each other closely.
// Every release asks others for a window of releases, drawn at random around one
// release of each that fits together with the rest, so that the set moving every
// package to those exists and hardly any other does. One exposure wants it.
// With spread each release asks packages of its own choice, so that every pair
// is tied; otherwise the releases of a package all ask the same ones.
func planted(r *rand.Rand, releases, asks, width int, spread bool) Input {
	const packages = 30
	named := func(i int) version.Package { return pkg(fmt.Sprintf("wren/p%d", i)) }
	release := func(n int) version.Version { return ver("wren/x", fmt.Sprintf("1.%d.0", n)) }
	window := func(low, high int) version.Range {
		var rng version.Range
		if low > 0 {
			v := release(low)
			rng.Introduced = &v
		}
		if high < releases {
			v := release(high)
			rng.Fixed = &v
		}
		return rng
	}
	others := func(i int) []int {
		list := r.Perm(packages - 1)[:asks]
		for k, q := range list {
			if q >= i {
				list[k]++
			}
		}
		return list
	}
	fits := make([]int, packages)
	for i := range fits {
		fits[i] = 1 + r.IntN(releases-1)
	}
	in := Input{Slots: 1000, Releases: map[version.Package][]Release{}}
	runs := map[version.Package]version.Version{}
	for i := range packages {
		same := others(i)
		list := make([]Release, releases)
		for n := range list {
			partners := same
			if spread {
				partners = others(i)
			}
			list[n].Version = release(n)
			for _, q := range partners {
				var low, high int
				switch {
				case n == 0 && !spread: // what runs mostly asks its neighbours to stay
					low, high = 0, 1
					if r.IntN(10) == 0 {
						high = releases
					}
				case n == fits[i]:
					low = max(0, fits[q]-r.IntN(width))
					high = max(low+width, fits[q]+1)
				default:
					low = max(0, 1+r.IntN(releases-1)-r.IntN(width))
					high = low + width
				}
				list[n].Requires = append(list[n].Requires, Requirement{named(q), window(low, high)})
			}
		}
		in.Releases[named(i)] = list
		runs[named(i)] = release(0)
	}
	in.Advisories = []Advisory{{ID: "A1", Package: named(0), Ranges: []version.Range{window(0, 1)}, Severity: 90}}
	in.Deployments = []Deployment{{ID: "d1", Criticality: 1, Windows: everyDay, Packages: runs}}
	in.Exposures = opened(in)
	return in
}

// Rule 4 has no exception for sets that are hard to find.
func TestASetIsFoundWhereHardlyAnyFits(t *testing.T) {
	cases := 6
	if raceDetector {
		cases = 1
	}
	for _, shape := range []struct {
		releases, asks, width int
		spread                bool
	}{
		{30, 5, 16, false},
		{50, 6, 26, false},
		{60, 4, 22, false},
		{60, 8, 44, false},
		{30, 7, 16, true},
		{40, 7, 20, true},
	} {
		for seed := range cases {
			in := planted(rand.New(rand.NewPCG(uint64(seed), 5)), shape.releases, shape.asks, shape.width, shape.spread)
			judge := referee{in}
			for name, policy := range map[string]func(Input) []Upgrade{"Plan": Plan, "StartingPolicy": StartingPolicy} {
				up := map[version.Package]version.Version{}
				for _, u := range policy(in) {
					up[u.Package] = u.Version
				}
				if _, closed := up[pkg("wren/p0")]; !closed || !judge.keeps(in.Deployments[0], up) {
					t.Errorf("%s, %+v, seed %d: %d upgrades", name, shape, seed, len(up))
				}
			}
		}
	}
}

// ownVersions is three hundred deployments of the same thirty packages, each at
// old versions of its own, that one set of upgrades to newer releases serves.
// Every release requires the same ten others: within the old releases any old
// one of them, and from there on a window of them.
func ownVersions(r *rand.Rand) Input {
	const packages, asks, releases, width, old, count = 30, 10, 100, 60, 33, 300
	named := func(i int) version.Package { return pkg(fmt.Sprintf("wren/p%d", i)) }
	release := func(n int) version.Version { return ver("wren/x", fmt.Sprintf("1.%d.0", n)) }
	window := func(low, high int) version.Range {
		var rng version.Range
		if low > 0 {
			v := release(low)
			rng.Introduced = &v
		}
		if high < releases {
			v := release(high)
			rng.Fixed = &v
		}
		return rng
	}
	fits := make([]int, packages)
	for i := range fits {
		fits[i] = releases/2 + r.IntN(releases/2)
	}
	in := Input{Slots: 1000, Releases: map[version.Package][]Release{}}
	for i := range packages {
		partners := r.Perm(packages - 1)[:asks]
		list := make([]Release, releases)
		for n := range list {
			list[n].Version = release(n)
			for _, q := range partners {
				if q >= i {
					q++
				}
				low, high := 0, max(old, width)
				if n >= old {
					around := fits[q]
					if n != fits[i] {
						around = 1 + r.IntN(releases-1)
					}
					low = max(0, around-r.IntN(width))
					high = low + width
				}
				list[n].Requires = append(list[n].Requires, Requirement{named(q), window(low, high)})
			}
		}
		in.Releases[named(i)] = list
	}
	in.Advisories = []Advisory{{ID: "A1", Package: named(0), Ranges: []version.Range{window(0, old)}, Severity: 90}}
	for d := range count {
		runs := map[version.Package]version.Version{}
		for i := range packages {
			runs[named(i)] = release(r.IntN(old))
		}
		in.Deployments = append(in.Deployments, Deployment{ID: fmt.Sprintf("d%d", d), Criticality: int64(1 + d%5), Windows: everyDay, Packages: runs})
	}
	in.Exposures = opened(in)
	return in
}

// A set found for one deployment serves others at other versions, so that many
// of them cost little more than one.
func TestManyDeploymentsAtVersionsOfTheirOwnArePlannedInTime(t *testing.T) {
	in := ownVersions(rand.New(rand.NewPCG(0, 9)))
	started := time.Now()
	got := Plan(in)
	if took := time.Since(started); took > time.Second && !raceDetector {
		t.Errorf("took %v", took)
	}
	moves := map[string]map[version.Package]version.Version{}
	for _, u := range got {
		if moves[u.DeploymentID] == nil {
			moves[u.DeploymentID] = map[version.Package]version.Version{}
		}
		moves[u.DeploymentID][u.Package] = u.Version
	}
	judge := referee{in}
	for _, d := range in.Deployments {
		if up := moves[d.ID]; up[pkg("wren/p0")] == (version.Version{}) || !judge.keeps(d, up) {
			t.Fatalf("%s: %d upgrades", d.ID, len(up))
		}
	}
}

// tied is fullVolume with every release requiring ten others of its block of
// thirty packages, each within a range of its own around its number, on
// deployments that run one release number throughout.
func tied(ecosystem version.Ecosystem) Input {
	const packages, block = 100, 30
	r := rand.New(rand.NewPCG(1, 1))
	in := fullVolume(ecosystem, packages)
	named := func(i int) version.Package {
		return version.Package{Ecosystem: ecosystem, Name: fmt.Sprintf("p%d", i)}
	}
	for i := range packages - packages%block {
		list := in.Releases[named(i)]
		for n := range list {
			others := r.Perm(block - 1)[:10]
			for _, q := range others {
				if q >= i%block {
					q++
				}
				var rng version.Range
				if low := n - 1 - r.IntN(12); low > 0 {
					rng.Introduced = &list[low].Version
				}
				if high := n + 2 + r.IntN(11); high < len(list) {
					rng.Fixed = &list[high].Version
				}
				list[n].Requires = append(list[n].Requires, Requirement{named(i - i%block + q), rng})
			}
		}
	}
	for i := range in.Deployments {
		for pkg := range in.Deployments[i].Packages {
			list := in.Releases[pkg]
			in.Deployments[i].Packages[pkg] = list[i*7%(len(list)-1)].Version
		}
	}
	in.Exposures = opened(in)
	return in
}
