package pi

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

// RegexDeadline bounds one session's regex scan. RE2 runs in linear time, so
// this only guards very large files.
const RegexDeadline = 250 * time.Millisecond

// SearchWorkers is how many sessions are scanned at once.
const SearchWorkers = 4

const (
	maxSnippets = 5
	snippetMax  = 160
)

// Query is a parsed search: every word and phrase must appear somewhere in a
// session's user and assistant text; a regex needs one match.
type Query struct {
	Words   []string // lower case
	Phrases []string // lower case
	Regex   *regexp.Regexp
	Raw     string
}

// ParseQuery reads a search box. `re:<pattern>` is a regular expression
// (case-insensitive unless the pattern says otherwise); otherwise words are
// split on spaces and "quoted text" is a phrase.
func ParseQuery(s string) (Query, error) {
	q := Query{Raw: s}
	s = strings.TrimSpace(s)
	if rest, ok := strings.CutPrefix(s, "re:"); ok {
		if strings.TrimSpace(rest) == "" {
			return q, nil
		}
		re, err := regexp.Compile("(?i)" + rest)
		if err != nil {
			return q, fmt.Errorf("bad regex: %w", err)
		}
		q.Regex = re
		return q, nil
	}
	for len(s) > 0 {
		s = strings.TrimLeft(s, " \t")
		if s == "" {
			break
		}
		if s[0] == '"' {
			end := strings.IndexByte(s[1:], '"')
			if end < 0 { // an unclosed quote: the rest is the phrase
				if p := strings.ToLower(strings.TrimSpace(s[1:])); p != "" {
					q.Phrases = append(q.Phrases, p)
				}
				break
			}
			if p := strings.ToLower(strings.TrimSpace(s[1 : 1+end])); p != "" {
				q.Phrases = append(q.Phrases, p)
			}
			s = s[end+2:]
			continue
		}
		end := strings.IndexAny(s, " \t")
		if end < 0 {
			end = len(s)
		}
		q.Words = append(q.Words, strings.ToLower(s[:end]))
		s = s[end:]
	}
	return q, nil
}

// Empty reports whether the query matches nothing in particular.
func (q Query) Empty() bool { return q.Regex == nil && len(q.Words) == 0 && len(q.Phrases) == 0 }

// Hit is one matching session with the lines that matched.
type Hit struct {
	Sum      Summary
	Snippets []string
	Partial  bool // the regex deadline cut the scan short
}

// messageText returns the user or assistant text of a session line, or "" for
// anything else: tool calls, tool results, thinking, bash output, metadata.
func messageText(line []byte) string {
	var e struct {
		Type    string `json:"type"`
		Message struct {
			Role    string          `json:"role"`
			Content json.RawMessage `json:"content"`
		} `json:"message"`
	}
	if json.Unmarshal(line, &e) != nil || e.Type != "message" {
		return ""
	}
	if e.Message.Role != "user" && e.Message.Role != "assistant" {
		return ""
	}
	var text string
	if json.Unmarshal(e.Message.Content, &text) == nil {
		return text
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(e.Message.Content, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, bl := range blocks {
		if bl.Type == "text" {
			b.WriteString(bl.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

// scanSession reads one session file against q.
func scanSession(ctx context.Context, sum Summary, q Query) (Hit, bool) {
	f, err := os.Open(sum.File)
	if err != nil {
		return Hit{}, false
	}
	defer f.Close()
	hit := Hit{Sum: sum}
	foundWord := make([]bool, len(q.Words))
	foundPhrase := make([]bool, len(q.Phrases))
	regexHit := false
	deadline := time.Now().Add(RegexDeadline)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 16<<20)
	for sc.Scan() {
		if ctx.Err() != nil {
			return Hit{}, false
		}
		if q.Regex != nil && time.Now().After(deadline) {
			hit.Partial = true
			break
		}
		text := messageText(sc.Bytes())
		if text == "" {
			continue
		}
		low := strings.ToLower(text)
		matched := false
		for i, w := range q.Words {
			if strings.Contains(low, w) {
				foundWord[i], matched = true, true
			}
		}
		for i, p := range q.Phrases {
			if strings.Contains(low, p) {
				foundPhrase[i], matched = true, true
			}
		}
		if q.Regex != nil && q.Regex.MatchString(text) {
			regexHit, matched = true, true
		}
		if matched && len(hit.Snippets) < maxSnippets {
			for _, ln := range strings.Split(text, "\n") {
				if lineMatches(ln, q) {
					hit.Snippets = append(hit.Snippets, snippet(ln, q))
					if len(hit.Snippets) == maxSnippets {
						break
					}
				}
			}
		}
	}
	if q.Regex != nil {
		return hit, regexHit
	}
	for _, ok := range foundWord {
		if !ok {
			return Hit{}, false
		}
	}
	for _, ok := range foundPhrase {
		if !ok {
			return Hit{}, false
		}
	}
	return hit, true
}

func lineMatches(ln string, q Query) bool {
	low := strings.ToLower(ln)
	for _, w := range q.Words {
		if strings.Contains(low, w) {
			return true
		}
	}
	for _, p := range q.Phrases {
		if strings.Contains(low, p) {
			return true
		}
	}
	return q.Regex != nil && q.Regex.MatchString(ln)
}

func snippet(ln string, q Query) string {
	ln = strings.TrimSpace(ln)
	return clip(ln, snippetMax)
}

// Search scans sums for q on SearchWorkers workers and streams each hit as it
// is found. The channel closes when the scan ends or ctx is cancelled. Order is
// not guaranteed: sort the collected hits. Message text is read here and never
// stored.
func Search(ctx context.Context, sums []Summary, q Query) <-chan Hit {
	out := make(chan Hit, SearchWorkers)
	if q.Empty() {
		close(out)
		return out
	}
	work := make(chan Summary)
	var wg sync.WaitGroup
	for i := 0; i < SearchWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for s := range work {
				if h, ok := scanSession(ctx, s, q); ok {
					select {
					case out <- h:
					case <-ctx.Done():
						return
					}
				}
			}
		}()
	}
	go func() {
		defer func() {
			close(work)
			wg.Wait()
			close(out)
		}()
		for _, s := range sums {
			select {
			case work <- s:
			case <-ctx.Done():
				return
			}
		}
	}()
	return out
}
