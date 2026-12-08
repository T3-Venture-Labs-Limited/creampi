package chat

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// webHit is one page a web tool returned.
type webHit struct{ title, url string }

var (
	mdLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\(<?(https?://[^)>\s]+)>?\)`)
	jsonURLRe   = regexp.MustCompile(`"url"\s*:\s*"([^"]+)"`)
	jsonTitleRe = regexp.MustCompile(`"title"\s*:\s*"([^"]*)"`)
)

// webHits reads the pages out of a web tool's result: the Parallel tools return
// JSON ({"results":[{"url","title",…}]}) that may have been cut short, and a
// research answer lists its sources as Markdown links.
func webHits(text string) []webHit {
	var doc struct {
		Results []struct {
			URL   string `json:"url"`
			Title string `json:"title"`
		} `json:"results"`
	}
	if json.Unmarshal([]byte(text), &doc) == nil && len(doc.Results) > 0 {
		out := make([]webHit, 0, len(doc.Results))
		for _, r := range doc.Results {
			out = append(out, webHit{title: r.Title, url: r.URL})
		}
		return out
	}
	// cut-off JSON: pair each "url" with the "title" that follows it (or the nearest before)
	if us := jsonURLRe.FindAllStringSubmatchIndex(text, -1); len(us) > 0 {
		var out []webHit
		for i, u := range us {
			end := len(text)
			if i+1 < len(us) {
				end = us[i+1][0]
			}
			title := ""
			if m := jsonTitleRe.FindStringSubmatch(text[u[0]:end]); m != nil {
				title = m[1]
			}
			out = append(out, webHit{title: title, url: text[u[2]:u[3]]})
		}
		return out
	}
	var out []webHit
	seen := map[string]bool{}
	for _, m := range mdLinkRe.FindAllStringSubmatch(text, -1) {
		if !seen[m[2]] {
			seen[m[2]] = true
			out = append(out, webHit{title: m[1], url: m[2]})
		}
	}
	return out
}

func webMain(t *ToolRow) string {
	switch t.Name {
	case "web_fetch":
		if us, ok := t.args["urls"].([]any); ok && len(us) > 0 {
			s, _ := us[0].(string)
			if len(us) > 1 {
				s += fmt.Sprintf(" +%d", len(us)-1)
			}
			return s
		}
	case "web_search":
		if qs, ok := t.args["search_queries"].([]any); ok && len(qs) > 0 {
			var parts []string
			for _, q := range qs {
				if s, ok := q.(string); ok {
					parts = append(parts, s)
				}
			}
			return strings.Join(parts, " · ")
		}
		return t.str("objective")
	}
	return t.firstStr("query", "objective", "url")
}

func webSummary(t *ToolRow) (string, bool) {
	if t.Status < ToolOK || t.Status == ToolError {
		return "", false
	}
	n := len(webHits(t.result))
	switch {
	case n == 0:
		return "", false
	case t.Name == "web_fetch":
		return countOf(n, "page", "pages"), false
	case t.Name == "web_research":
		return countOf(n, "source", "sources"), false
	}
	return countOf(n, "result", "results"), false
}

func webBody(t *ToolRow, c bodyCtx) toolBody {
	if t.Status == ToolError {
		return plainBody(t, c)
	}
	hits := webHits(t.result)
	if len(hits) == 0 {
		return plainBody(t, c)
	}
	var all []string
	for _, h := range hits {
		title := h.title
		if title == "" {
			title = h.url
		}
		all = append(all, ansi.Truncate(c.st.Subtle.Render(title), c.width, "…"))
		if h.title != "" {
			all = append(all, ansi.Truncate("  "+c.st.Faint.Render(h.url), c.width, "…"))
		}
	}
	return capLines(all, c.want, func(s string) string { return s })
}

func init() {
	registry["web"] = toolRenderer{
		main:    webMain,
		skip:    []string{"search_queries", "urls", "query", "objective", "url"},
		summary: webSummary,
		body:    webBody,
		kind:    kindSearch,
	}
}
