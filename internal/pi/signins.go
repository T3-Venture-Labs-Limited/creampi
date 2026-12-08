package pi

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Sign-in kinds as Pi stores them in auth.json.
const (
	SignInOAuth  = "oauth"   // a subscription login (/login)
	SignInAPIKey = "api_key" // a stored key
)

// SignInKinds reads the profile's auth.json and returns each provider's sign-in kind, and nothing
// else: no credential leaves this function, and the file's bytes are cleared before it returns. A
// missing or unreadable file is no sign-ins.
func SignInKinds(agentDir string) map[string]string {
	out := map[string]string{}
	if agentDir == "" {
		return out
	}
	b, err := os.ReadFile(filepath.Join(agentDir, "auth.json"))
	if err != nil {
		return out
	}
	defer clear(b)
	var entries map[string]json.RawMessage
	if json.Unmarshal(b, &entries) != nil {
		return out
	}
	for provider, raw := range entries { // one entry Pi does not write the usual way spoils no other
		var e struct {
			Type string `json:"type"`
		}
		err := json.Unmarshal(raw, &e)
		clear(raw) // the entry's copy holds its credential too
		if err != nil {
			continue
		}
		if k := strings.ToLower(strings.TrimSpace(e.Type)); k == SignInOAuth || k == SignInAPIKey {
			out[strings.ToLower(provider)] = k
		}
	}
	return out
}
