package app

import (
	"sort"
	"strings"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/config"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
)

// Which provider a model is picked from matters: the same model id is often offered by a
// subscription you pay for and by a fallback service that bills per use. The picker therefore
// lists subscriptions first, names every provider's kind, keeps a fallback provider's copy of a
// model that a better provider offers out of the way, and, when the config says so, keeps a fallback
// provider to the model families it is for. Everything hidden by that is one key away (a).

type provKind int

const (
	kindSubscription provKind = iota
	kindAPIKey
	kindFallback
)

// Default policy, overridden by the "models" section of creampi's config. A subscription is a provider
// the profile signed in to with OAuth (Pi's /login), read from its auth.json; nothing is a subscription
// by name. The only built-in fallback is OpenRouter, a per-use aggregator for everyone.
var (
	defaultFallback = []string{"openrouter"}
	// No fallback provider is restricted to certain model families unless the config says so
	// ("models.restrictedTo", for example {"opencode-go": ["glm", "kimi"]}).
	defaultRestricted = map[string][]string{}
)

type modelPolicy struct {
	subs, fallback map[string]bool
	restricted     map[string][]string
}

// policyFrom builds the policy from the config and the profile's sign-in kinds (pi.SignInKinds).
func policyFrom(c config.ModelPolicy, signIns map[string]string) modelPolicy {
	set := func(list []string) map[string]bool {
		out := map[string]bool{}
		for _, p := range list {
			out[strings.ToLower(strings.TrimSpace(p))] = true
		}
		return out
	}
	subs := c.Subscriptions
	if len(subs) == 0 {
		for provider, kind := range signIns {
			if kind == pi.SignInOAuth {
				subs = append(subs, provider)
			}
		}
	}
	fallback := c.Fallback
	if len(fallback) == 0 {
		fallback = defaultFallback
	}
	p := modelPolicy{subs: set(subs), fallback: set(fallback), restricted: defaultRestricted}
	if len(c.RestrictedTo) > 0 {
		p.restricted = map[string][]string{}
		for k, v := range c.RestrictedTo {
			p.restricted[strings.ToLower(k)] = v
		}
	}
	return p
}

func (p modelPolicy) kind(provider string) provKind {
	provider = strings.ToLower(provider)
	switch {
	case p.subs[provider]:
		return kindSubscription
	case p.fallback[provider]:
		return kindFallback
	}
	return kindAPIKey
}

// canonModel reduces a model id to what identifies the model across providers: no provider
// prefix, no ":free" style suffix, dots and dashes alike.
func canonModel(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if i := strings.LastIndex(id, "/"); i >= 0 {
		id = id[i+1:]
	}
	if i := strings.Index(id, ":"); i >= 0 {
		id = id[:i]
	}
	return strings.NewReplacer(".", "-", "_", "-").Replace(id)
}

// modelRows is the picker's order and content: which models are listed, grouped by provider, and how
// many were left out and why.
type modelGroup struct {
	provider string
	kind     provKind
	models   []modelInfo
}

func (p modelPolicy) groups(all []modelInfo, filter string, showAll bool) (groups []modelGroup, hidden int) {
	offeredBetter := map[string]bool{} // canonical ids a non-fallback provider offers
	for _, md := range all {
		if p.kind(md.Provider) != kindFallback {
			offeredBetter[canonModel(md.ID)] = true
		}
	}
	by := map[string]*modelGroup{}
	for _, md := range all {
		name := md.Name
		if name == "" {
			name = md.ID
		}
		if filter != "" && !strings.Contains(strings.ToLower(name), filter) && !strings.Contains(strings.ToLower(md.ID), filter) && !strings.Contains(strings.ToLower(md.Provider), filter) {
			continue
		}
		k := p.kind(md.Provider)
		if k == kindFallback && !showAll {
			if offeredBetter[canonModel(md.ID)] || !p.allowedOnFallback(md) {
				hidden++
				continue
			}
		}
		g := by[md.Provider]
		if g == nil {
			g = &modelGroup{provider: md.Provider, kind: k}
			by[md.Provider] = g
		}
		g.models = append(g.models, md)
	}
	for _, g := range by {
		groups = append(groups, *g)
	}
	sort.SliceStable(groups, func(i, j int) bool {
		if groups[i].kind != groups[j].kind {
			return groups[i].kind < groups[j].kind
		}
		return groups[i].provider < groups[j].provider
	})
	return groups, hidden
}

// allowedOnFallback says whether a fallback provider is meant for this model: a provider with no
// restriction (OpenRouter) is, and one with a list (OpenCode Go) only for the families on it.
func (p modelPolicy) allowedOnFallback(md modelInfo) bool {
	fams, ok := p.restricted[strings.ToLower(md.Provider)]
	if !ok {
		return true
	}
	id := canonModel(md.ID)
	for _, f := range fams {
		if strings.Contains(id, strings.ToLower(f)) {
			return true
		}
	}
	return false
}

// kindLabel is what a provider's header says about it.
func (p modelPolicy) kindLabel(provider string) string {
	switch p.kind(provider) {
	case kindSubscription:
		return "subscription"
	case kindFallback:
		if provider == "openrouter" {
			return "last resort: billed per use"
		}
		if fams, ok := p.restricted[strings.ToLower(provider)]; ok && len(fams) > 0 {
			return "fallback · only for " + strings.Join(fams, ", ")
		}
		return "fallback"
	}
	return "API key"
}
