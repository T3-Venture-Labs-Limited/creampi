package proc

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/T3-Venture-Labs-Limited/creampi/internal/harness"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/pi"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/settings"
	"github.com/T3-Venture-Labs-Limited/creampi/internal/skills"
)

// Task 3.4: package extension filters follow the same rules as skill filters
// (user filter, project delta with autoload:false, project replacement). This
// starts real Pi on every combination and compares the extensions it loaded
// (their /fx-* commands) with what creampi computes, so the Packages tab can
// write extension filters with the same confidence as skill filters.
func TestComputedExtensionStatesAgreeWithWhatPiLoads(t *testing.T) {
	users := map[string]string{"omitted": ``, "none": `,"extensions":[]`, "inc-b": `,"extensions":["extensions/b.ts"]`, "minus-b": `,"extensions":["-extensions/b.ts"]`}
	projs := map[string]string{"!b*": `["!extensions/b*"]`, "+a": `["+extensions/a.ts"]`, "-b": `["-extensions/b.ts"]`, "[]": `[]`, "plain a": `["extensions/a.ts"]`}
	var keys []string
	for u := range users {
		for d := range projs {
			keys = append(keys, u+" | "+d)
		}
	}
	sort.Strings(keys)
	bad := 0
	for _, k := range keys {
		u, d, _ := strings.Cut(k, " | ")
		for _, replace := range []bool{false, true} {
			e := harness.New(t)
			work := e.WorkDir
			_ = os.MkdirAll(filepath.Join(work, ".git"), 0o755)
			writeFile(t, filepath.Join(e.AgentDir, "trust.json"), `{"`+work+`": true}`)
			root := filepath.Join(e.Root, "pkg")
			writeFile(t, filepath.Join(root, "package.json"), `{"name":"pkg","version":"1.0.0","pi":{"extensions":["./extensions"]}}`)
			for _, n := range []string{"a", "b", "c"} {
				writeFile(t, filepath.Join(root, "extensions", n+".ts"),
					"export default function (pi: any) { pi.registerCommand(\"fx-"+n+"\", { description: \"fx\", handler: async () => {} }); }\n")
			}
			src, _ := json.Marshal(root)
			us, _ := os.ReadFile(filepath.Join(e.AgentDir, "settings.json"))
			var m map[string]any
			_ = json.Unmarshal(us, &m)
			var pk map[string]any
			_ = json.Unmarshal([]byte(`{"source":`+string(src)+users[u]+`}`), &pk)
			m["packages"] = []any{pk}
			nb, _ := json.Marshal(m)
			writeFile(t, filepath.Join(e.AgentDir, "settings.json"), string(nb))
			auto := `,"autoload":false`
			if replace {
				auto = ``
			}
			writeFile(t, filepath.Join(work, ".pi", "settings.json"), `{"packages":[{"source":`+string(src)+auto+`,"extensions":`+projs[d]+`}]}`)

			set := settings.Load(e.AgentDir, work)
			computed := ""
			for _, ep := range set.EffectivePackages() {
				for _, n := range []string{"a", "b", "c"} {
					if on, _ := skills.PackageItemState(ep, "extensions", filepath.Join(root, "extensions", n+".ts"), root); on {
						computed += n
					}
				}
			}

			sp := spec(t, e, pi.Target{New: true, ID: pi.NewID()})
			r, err := Start(context.Background(), sp)
			if err != nil {
				t.Fatal(err)
			}
			resp, _ := r.Client().Call(context.Background(), map[string]any{"type": "get_commands"})
			var dd struct{ Commands []pi.Command }
			_ = json.Unmarshal(resp.Data, &dd)
			r.Stop()
			real := ""
			for _, n := range []string{"a", "b", "c"} {
				for _, c := range dd.Commands {
					if c.Name == "fx-"+n {
						real += n
					}
				}
			}
			mode := "delta"
			if replace {
				mode = "replace"
			}
			if computed != real {
				bad++
				t.Errorf("user %-8s project %-7s %-8s: computed %q, Pi loaded %q", u, mode, d, computed, real)
			} else {
				t.Logf("user %-8s project %-7s %-8s -> %q", u, mode, d, real)
			}
		}
	}
	if bad > 0 {
		t.Logf("%d combinations differ", bad)
	}
}
