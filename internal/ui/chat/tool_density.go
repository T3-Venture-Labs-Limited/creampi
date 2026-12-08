package chat

// Density is how much of a tool's output the transcript shows (setting
// "toolDensity"). Failed calls always show their error body.
type Density int

const (
	Balanced Density = iota // the default
	Compact
	Verbose
)

// ParseDensity reads the setting; anything unknown is Balanced.
func ParseDensity(s string) Density {
	switch s {
	case "compact":
		return Compact
	case "verbose":
		return Verbose
	}
	return Balanced
}

func (d Density) String() string {
	switch d {
	case Compact:
		return "compact"
	case Verbose:
		return "verbose"
	}
	return "balanced"
}

// bodyKind groups tools that share a density limit.
type bodyKind int

const (
	kindOther bodyKind = iota
	kindBash
	kindEdit
	kindRead
	kindSearch
)

const hidden = -1 // no body until the row is expanded

// limit is how many body lines a collapsed row shows: hidden for none.
// A failed call shows its error at least as far as the generic limit.
func (d Density) limit(k bodyKind, failed bool) int {
	n := d.table(k)
	if failed && n < 0 {
		return d.table(kindOther)
	}
	return n
}

func (d Density) table(k bodyKind) int {
	switch d {
	case Compact:
		switch k {
		case kindRead, kindSearch:
			return hidden
		case kindBash:
			return 3
		case kindEdit:
			return 6
		}
		return 3
	case Verbose:
		return 20
	}
	// Balanced: a read or a search shows its summary line and no contents until expanded.
	if k == kindRead || k == kindSearch {
		return hidden
	}
	return 10
}
