package pi

import "sort"

// TreeRow is one session in tree order.
type TreeRow struct {
	Sum   Summary
	Depth int
}

// Tree orders sessions so a forked session sits under the session it came from.
// A session whose parent is not in the list is a root. Roots and siblings are
// newest first. Cycles cannot loop: each session is placed once.
func Tree(sums []Summary) []TreeRow {
	byFile := map[string]int{}
	for i, s := range sums {
		byFile[s.File] = i
	}
	kids := map[string][]int{}
	var roots []int
	for i, s := range sums {
		if _, ok := byFile[s.Parent]; ok && s.Parent != "" && s.Parent != s.File {
			kids[s.Parent] = append(kids[s.Parent], i)
		} else {
			roots = append(roots, i)
		}
	}
	newest := func(ix []int) {
		sort.SliceStable(ix, func(a, b int) bool { return sums[ix[a]].Mod.After(sums[ix[b]].Mod) })
	}
	newest(roots)
	var out []TreeRow
	placed := make([]bool, len(sums))
	var walk func(i, depth int)
	walk = func(i, depth int) {
		if placed[i] {
			return
		}
		placed[i] = true
		out = append(out, TreeRow{Sum: sums[i], Depth: depth})
		k := kids[sums[i].File]
		newest(k)
		for _, c := range k {
			walk(c, depth+1)
		}
	}
	for _, r := range roots {
		walk(r, 0)
	}
	for i := range sums { // members of a parent cycle have no root: show them last
		if !placed[i] {
			walk(i, 0)
		}
	}
	return out
}
