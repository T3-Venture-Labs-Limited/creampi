package app

import "github.com/T3-Venture-Labs-Limited/creampi/internal/config"

// PreferredProvider picks the provider to use for a model that several offer, by the same policy
// as the model picker: a subscription, then a provider used with an API key, then a fallback.
// Within a kind the first in the list wins, so the choice is the same every time. signIns are the
// profile's sign-in kinds (pi.SignInKinds). It returns "" for no providers.
func PreferredProvider(cfg config.ModelPolicy, signIns map[string]string, providers []string) string {
	p := policyFrom(cfg, signIns)
	best, bestKind := "", provKind(99)
	for _, name := range providers {
		if k := p.kind(name); k < bestKind {
			best, bestKind = name, k
		}
	}
	return best
}
