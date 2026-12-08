package usage

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const secret = "SECRET-TOKEN-VALUE-1234567890"

// serve answers every request with the given status and body, and records what it saw.
type seen struct {
	path, query string
	header      http.Header
}

func serve(t *testing.T, status int, body string, rec *[]seen) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec != nil {
			*rec = append(*rec, seen{r.URL.Path, r.URL.RawQuery, r.Header.Clone()})
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(s.Close)
	return s
}

func read(t *testing.T, r Reader, cred string) (Report, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return r.Read(ctx, cred)
}

func claudeAt(t *testing.T, url string) *Claude {
	r, err := NewClaudeAt(url)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func win(rep Report, name string) (Window, bool) {
	for _, w := range rep.Windows {
		if w.Name == name {
			return w, true
		}
	}
	return Window{}, false
}

// ---- Claude ----

func TestClaudeReadsTheWindowsAndSendsTheRightHeaders(t *testing.T) {
	var rec []seen
	s := serve(t, 200, `{"five_hour":{"utilization":3.0,"resets_at":"2026-10-24T16:49:59.989053+00:00"},
		"seven_day":{"utilization":5.0,"resets_at":"2026-10-31T04:59:59.989072+00:00"},
		"seven_day_sonnet":null,"seven_day_opus":{"utilization":40,"resets_at":null},
		"extra_usage":{"is_enabled":false},"limits":[{"kind":"x"}],"tangelo":null}`, &rec)
	rep, err := read(t, claudeAt(t, s.URL), secret)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Windows) != 3 {
		t.Fatalf("windows = %+v", rep.Windows)
	}
	w, _ := win(rep, "5-hour")
	if w.Percent != 3 || !w.HasPercent || w.ResetsAt.IsZero() || w.ResetsAt.Year() != 2026 {
		t.Errorf("5-hour = %+v", w)
	}
	if o, ok := win(rep, "Weekly Opus"); !ok || o.Percent != 40 || !o.ResetsAt.IsZero() {
		t.Errorf("a window with no reset time keeps its bar: %+v", o)
	}
	if _, ok := win(rep, "Weekly Sonnet"); ok {
		t.Error("a null window must be skipped")
	}
	if len(rec) != 1 || rec[0].path != "/api/oauth/usage" {
		t.Fatalf("requests = %+v", rec)
	}
	h := rec[0].header
	if h.Get("Authorization") != "Bearer "+secret || h.Get("anthropic-beta") != "oauth-2025-04-20" {
		t.Errorf("headers = %v", h)
	}
}

func TestClaudeMissingFieldsAndChangedShapes(t *testing.T) {
	for name, body := range map[string]string{
		"no windows":      `{"extra_usage":{}}`,
		"empty object":    `{}`,
		"wrong type":      `{"five_hour":{"utilization":"lots"}}`,
		"an array":        `[1,2,3]`,
		"not json":        `<html>maintenance</html>`,
		"null":            `null`,
		"utilization nil": `{"five_hour":{"resets_at":"2026-10-24T16:49:59Z"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			s := serve(t, 200, body, nil)
			_, err := read(t, claudeAt(t, s.URL), secret)
			if !errors.Is(err, ErrUnreadable) {
				t.Errorf("err = %v, want ErrUnreadable", err)
			}
		})
	}
}

func TestClaudeAWindowWithoutAResetTimeStillShows(t *testing.T) {
	s := serve(t, 200, `{"five_hour":{"utilization":12}}`, nil)
	rep, err := read(t, claudeAt(t, s.URL), secret)
	if err != nil || len(rep.Windows) != 1 || !rep.Windows[0].ResetsAt.IsZero() {
		t.Errorf("%+v, %v", rep, err)
	}
}

func TestPercentagesAreKeptInRange(t *testing.T) {
	s := serve(t, 200, `{"five_hour":{"utilization":140},"seven_day":{"utilization":-3}}`, nil)
	rep, _ := read(t, claudeAt(t, s.URL), secret)
	if rep.Windows[0].Percent != 100 || rep.Windows[1].Percent != 0 {
		t.Errorf("%+v", rep.Windows)
	}
}

func TestHTTPFailuresGiveFixedMessages(t *testing.T) {
	for code, want := range map[int]*Error{401: ErrExpired, 403: ErrRefused, 404: ErrUnreadable, 429: ErrUnreadable, 500: ErrUnreadable, 503: ErrUnreadable} {
		s := serve(t, code, `{"error":"`+secret+` is bad"}`, nil)
		_, err := read(t, claudeAt(t, s.URL), secret)
		if err != error(want) {
			t.Errorf("HTTP %d: err = %v, want %v", code, err, want)
		}
		if err != nil && strings.Contains(err.Error(), secret) {
			t.Errorf("HTTP %d: the error leaks the credential: %v", code, err)
		}
	}
}

func TestATimeoutIsReportedAsOneAndDoesNotBlock(t *testing.T) {
	block := make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-block }))
	t.Cleanup(func() { close(block); s.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := claudeAt(t, s.URL).Read(ctx, secret)
	if err != ErrTimeout || time.Since(start) > 3*time.Second {
		t.Errorf("err = %v after %v", err, time.Since(start))
	}
}

func TestAnUnreachableServiceIsOneFixedMessage(t *testing.T) {
	s := httptest.NewServer(http.NotFoundHandler())
	url := s.URL
	s.Close()
	_, err := read(t, claudeAt(t, url), secret)
	if err != ErrNetwork {
		t.Errorf("err = %v", err)
	}
}

func TestARedirectToAnotherHostIsRefusedAndTheCredentialNeverFollows(t *testing.T) {
	var other atomic.Int32
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		other.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Errorf("the credential reached another host")
		}
		_, _ = w.Write([]byte(`{"five_hour":{"utilization":1}}`))
	}))
	t.Cleanup(evil.Close)
	// 127.0.0.1:A redirects to localhost:B: a different host string
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, strings.Replace(evil.URL, "127.0.0.1", "localhost", 1)+"/steal", http.StatusFound)
	}))
	t.Cleanup(good.Close)
	_, err := read(t, claudeAt(t, good.URL), secret)
	if err == nil {
		t.Fatal("a redirect to another host must fail")
	}
	if other.Load() != 0 {
		t.Errorf("the other host was contacted %d times", other.Load())
	}
}

func TestARedirectOnTheSameHostIsFollowed(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/api/oauth/usage", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/moved", http.StatusFound) })
	mux.HandleFunc("/moved", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"five_hour":{"utilization":7}}`))
	})
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	rep, err := read(t, claudeAt(t, s.URL), secret)
	if err != nil || rep.Windows[0].Percent != 7 {
		t.Errorf("%+v, %v", rep, err)
	}
}

func TestCredentialsAreOnlySentOverHTTPS(t *testing.T) {
	if _, err := NewClaudeAt("http://api.anthropic.com"); err == nil {
		t.Error("plain http to a real host must be refused")
	}
	for _, ok := range []string{"http://127.0.0.1:9", "http://localhost:9", "https://api.anthropic.com"} {
		if _, err := NewClaudeAt(ok); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	if _, err := NewClaudeAt("not a url"); err == nil {
		t.Error("a bad URL must be refused")
	}
}

func TestEveryRealReaderIsPinnedToItsOwnHost(t *testing.T) {
	want := map[string]string{
		"anthropic": "api.anthropic.com", "openai-codex": "chatgpt.com", "openrouter": "openrouter.ai",
		"xai": "cli-chat-proxy.grok.com", "opencode-go": "opencode.ai",
	}
	got := map[string]string{}
	for _, r := range Readers() {
		var host string
		switch v := r.(type) {
		case *Claude:
			host = v.c.base.Host
			if v.c.base.Scheme != "https" {
				t.Error("not https")
			}
		case *ChatGPT:
			host = v.c.base.Host
		case *OpenRouter:
			host = v.c.base.Host
		case *XAI:
			host = v.c.base.Host
		case *OpenCodeGo:
			host = v.c.base.Host
		}
		got[r.ID()] = host
	}
	for id, h := range want {
		if got[id] != h {
			t.Errorf("%s reads from %q, want %q", id, got[id], h)
		}
	}
	if len(got) != len(want) {
		t.Errorf("readers = %v", got)
	}
}

// ---- ChatGPT ----

func fakeJWT(claims map[string]any) string {
	enc := func(v any) string { b, _ := json.Marshal(v); return base64.RawURLEncoding.EncodeToString(b) }
	return enc(map[string]any{"alg": "none"}) + "." + enc(claims) + "." + "sig"
}

func chatgptAt(t *testing.T, url string) *ChatGPT {
	r, err := NewChatGPTAt(url)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestChatGPTReadsTheTwoWindowsAndTheAccountComesFromTheToken(t *testing.T) {
	var rec []seen
	s := serve(t, 200, `{"plan_type":"plus","rate_limit":{
		"primary_window":{"used_percent":4.0,"limit_window_seconds":18000,"reset_at":1779754106},
		"secondary_window":{"used_percent":12.5,"limit_window_seconds":604800,"reset_at":1780192198}},
		"credits":{"has_credits":true,"unlimited":false,"balance":"1250"}}`, &rec)
	tok := fakeJWT(map[string]any{"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-123", "chatgpt_plan_type": "plus"}})
	rep, err := read(t, chatgptAt(t, s.URL), tok)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Plan != "plus" || len(rep.Windows) != 2 {
		t.Fatalf("%+v", rep)
	}
	a, _ := win(rep, "5-hour")
	b, _ := win(rep, "Weekly")
	if a.Percent != 4 || b.Percent != 12.5 || a.ResetsAt.Unix() != 1779754106 {
		t.Errorf("windows = %+v %+v", a, b)
	}
	if len(rep.Lines) != 1 || !strings.Contains(rep.Lines[0], "1250") {
		t.Errorf("lines = %v", rep.Lines)
	}
	h := rec[0].header
	if h.Get("ChatGPT-Account-Id") != "acct-123" || h.Get("Authorization") != "Bearer "+tok || rec[0].path != "/backend-api/wham/usage" {
		t.Errorf("request = %+v", rec[0])
	}
}

func TestChatGPTWindowNamesFollowTheirLengthAndMillisecondResetsWork(t *testing.T) {
	s := serve(t, 200, `{"rate_limit":{"primary_window":{"used_percent":1,"limit_window_seconds":86400,"reset_at":1779754106000},
		"secondary_window":{"used_percent":2}}}`, nil)
	tok := fakeJWT(map[string]any{"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "a"}})
	rep, err := read(t, chatgptAt(t, s.URL), tok)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Windows[0].Name != "1-day" || rep.Windows[0].ResetsAt.Unix() != 1779754106 || rep.Windows[1].Name != "Weekly" {
		t.Errorf("%+v", rep.Windows)
	}
}

func TestChatGPTResetAfterSecondsIsRelativeToNow(t *testing.T) {
	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	timeNow = func() time.Time { return now }
	defer func() { timeNow = time.Now }()
	s := serve(t, 200, `{"rate_limit":{"primary_window":{"used_percent":1,"reset_after_seconds":3600}}}`, nil)
	tok := fakeJWT(map[string]any{"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "a"}})
	rep, _ := read(t, chatgptAt(t, s.URL), tok)
	if !rep.Windows[0].ResetsAt.Equal(now.Add(time.Hour)) {
		t.Errorf("%v", rep.Windows[0].ResetsAt)
	}
}

func TestChatGPTWithoutAnAccountClaimMakesNoRequest(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	t.Cleanup(s.Close)
	for _, tok := range []string{"opaque-not-a-jwt", fakeJWT(map[string]any{"sub": "x"}), fakeJWT(map[string]any{"https://api.openai.com/auth": map[string]any{}}), "a.b.c"} {
		if _, err := read(t, chatgptAt(t, s.URL), tok); err != ErrUnreadable {
			t.Errorf("token %q: err = %v", tok, err)
		}
	}
	if calls.Load() != 0 {
		t.Errorf("%d requests were made without an account id", calls.Load())
	}
}

func TestChatGPTShapesThatAreNotUsage(t *testing.T) {
	tok := fakeJWT(map[string]any{"https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "a"}})
	for name, body := range map[string]string{"null rate limit": `{"plan_type":"pro","rate_limit":null,"credits":null}`, "empty": `{}`, "string": `"x"`} {
		s := serve(t, 200, body, nil)
		if _, err := read(t, chatgptAt(t, s.URL), tok); err != ErrUnreadable {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	s := serve(t, 200, `{"credits":{"unlimited":true}}`, nil)
	rep, err := read(t, chatgptAt(t, s.URL), tok)
	if err != nil || len(rep.Lines) != 1 || rep.Lines[0] != "credits: unlimited" {
		t.Errorf("%+v, %v", rep, err)
	}
	s = serve(t, 401, `{}`, nil)
	if _, err := read(t, chatgptAt(t, s.URL), tok); err != ErrExpired {
		t.Errorf("401: %v", err)
	}
}

// ---- OpenRouter ----

func orAt(t *testing.T, url string) *OpenRouter {
	r, err := NewOpenRouterAt(url)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func orServer(t *testing.T, keyBody string, creditsStatus int, creditsBody string, rec *[]seen) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if rec != nil {
			*rec = append(*rec, seen{r.URL.Path, r.URL.RawQuery, r.Header.Clone()})
		}
		switch r.URL.Path {
		case "/api/v1/key":
			_, _ = w.Write([]byte(keyBody))
		case "/api/v1/credits":
			w.WriteHeader(creditsStatus)
			_, _ = w.Write([]byte(creditsBody))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestOpenRouterShowsUsedLimitRemainingAndCredits(t *testing.T) {
	var rec []seen
	s := orServer(t, `{"data":{"label":"sk-or-v1-abc...xyz","limit":100,"limit_remaining":74.5,"limit_reset":"monthly","usage":25.5,"is_free_tier":false}}`,
		200, `{"data":{"total_credits":100.5,"total_usage":25.75}}`, &rec)
	t.Cleanup(s.Close)
	rep, err := read(t, orAt(t, s.URL), secret)
	if err != nil {
		t.Fatal(err)
	}
	w := rep.Windows[0]
	if !w.HasPercent || w.Percent != 25.5 || !strings.Contains(w.Detail, "$25.50 of $100.00") || !strings.Contains(w.Detail, "$74.50 left") || !strings.Contains(w.Detail, "resets monthly") {
		t.Errorf("window = %+v", w)
	}
	if len(rep.Lines) != 1 || !strings.Contains(rep.Lines[0], "$74.75 left") {
		t.Errorf("lines = %v", rep.Lines)
	}
	for _, r := range rec {
		if r.header.Get("Authorization") != "Bearer "+secret {
			t.Errorf("%s sent %v", r.path, r.header)
		}
	}
	if strings.Contains(strings.Join(append(rep.Lines, w.Detail, w.Name), "|"), "sk-or") {
		t.Error("the key's label must never be shown")
	}
}

func TestOpenRouterANonManagementKeyStillShowsItsUsage(t *testing.T) {
	s := orServer(t, `{"data":{"limit":null,"limit_remaining":null,"usage":3.2}}`, 403, `{"error":{"message":"management key required"}}`, nil)
	t.Cleanup(s.Close)
	rep, err := read(t, orAt(t, s.URL), secret)
	if err != nil {
		t.Fatal(err)
	}
	if rep.Windows[0].HasPercent || !strings.Contains(rep.Windows[0].Detail, "$3.20 used") || !strings.Contains(rep.Windows[0].Detail, "no limit") || len(rep.Lines) != 0 {
		t.Errorf("%+v", rep)
	}
}

func TestOpenRouterBadKeyAndChangedShape(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	t.Cleanup(s.Close)
	if _, err := read(t, orAt(t, s.URL), secret); err != ErrExpired {
		t.Errorf("401: %v", err)
	}
	s2 := orServer(t, `{"data":{"label":"x"}}`, 200, `{}`, nil)
	t.Cleanup(s2.Close)
	if _, err := read(t, orAt(t, s2.URL), secret); err != ErrUnreadable {
		t.Errorf("no usage fields: %v", err)
	}
	s3 := orServer(t, `{"data":null}`, 200, `{}`, nil)
	t.Cleanup(s3.Close)
	if _, err := read(t, orAt(t, s3.URL), secret); err != ErrUnreadable {
		t.Errorf("null data: %v", err)
	}
}

// ---- xAI ----

func xaiAt(t *testing.T, url string) *XAI {
	r, err := NewXAIAt(url)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestXAIReadsTheWeeklyCreditPeriod(t *testing.T) {
	var rec []seen
	s := serve(t, 200, `{"config":{"currentPeriod":{"type":"USAGE_PERIOD_TYPE_WEEKLY","start":"2026-10-21T11:22:02.351+00:00","end":"2026-10-28T11:22:02.351+00:00"},
		"creditUsagePercent":42.5,"productUsage":[{"product":"GrokBot","usagePercent":30},{"product":"Build","usagePercent":12.5}],
		"isUnifiedBillingUser":true,"prepaidBalance":{"val":0}}}`, &rec)
	rep, err := read(t, xaiAt(t, s.URL), secret)
	if err != nil {
		t.Fatal(err)
	}
	w := rep.Windows[0]
	if w.Name != "Weekly" || w.Percent != 42.5 || w.ResetsAt.Day() != 28 || !strings.Contains(w.Detail, "GrokBot 30%") {
		t.Errorf("%+v", w)
	}
	if rec[0].path != "/v1/billing" || rec[0].query != "format=credits" || rec[0].header.Get("Authorization") != "Bearer "+secret {
		t.Errorf("request = %+v", rec[0])
	}
}

func TestXAIMissingAndChangedFields(t *testing.T) {
	s := serve(t, 200, `{"config":{"creditUsagePercent":5}}`, nil)
	rep, err := read(t, xaiAt(t, s.URL), secret)
	if err != nil || rep.Windows[0].Name != "Credits" || !rep.Windows[0].ResetsAt.IsZero() {
		t.Errorf("%+v, %v", rep, err)
	}
	for _, body := range []string{`{}`, `{"config":{}}`, `{"config":{"monthlyLimit":{"val":1}}}`, `[]`} {
		s := serve(t, 200, body, nil)
		if _, err := read(t, xaiAt(t, s.URL), secret); err != ErrUnreadable {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// ---- OpenCode Go ----

func ocgAt(t *testing.T, url string) *OpenCodeGo {
	r, err := NewOpenCodeGoAt(url)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestOpenCodeGoReadsItsThreeWindows(t *testing.T) {
	var rec []seen
	s := serve(t, 200, `{"usage":{"rolling":{"status":"ok","percent":0,"resetsAt":"2026-10-24T17:00:00.000Z"},
		"weekly":{"status":"ok","percent":76,"resetsAt":"2026-10-26T00:00:00.000Z"},
		"monthly":{"status":"limited","percent":100,"resetsAt":"2026-11-01T00:00:00.000Z"}}}`, &rec)
	rep, err := read(t, ocgAt(t, s.URL), secret)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Windows) != 3 || rep.Windows[0].Name != "5-hour" || rep.Windows[1].Percent != 76 || rep.Windows[2].Detail != "limited" || rep.Windows[0].Detail != "" {
		t.Errorf("%+v", rep.Windows)
	}
	if rec[0].path != "/inference/go/v1/usage" || rec[0].header.Get("Authorization") != "Bearer "+secret {
		t.Errorf("request = %+v", rec[0])
	}
}

func TestOpenCodeGoChangedShape(t *testing.T) {
	for _, body := range []string{`{}`, `{"usage":{}}`, `{"usage":{"rolling":{"status":"ok"}}}`, `[]`} {
		s := serve(t, 200, body, nil)
		if _, err := read(t, ocgAt(t, s.URL), secret); err != ErrUnreadable {
			t.Errorf("%s: %v", body, err)
		}
	}
}

// ---- providers with no reader ----

func TestAKnownSubscriptionWithoutAReaderSaysSoAndGivesItsConsole(t *testing.T) {
	var copilot *Unsupported
	for i := range NoReader {
		if NoReader[i].PiID == "github-copilot" {
			copilot = &NoReader[i]
		}
	}
	if copilot == nil {
		t.Fatal("GitHub Copilot is a known subscription without a reader")
	}
	e := copilot.Entry()
	if e.Note != "usage not available here" || !strings.HasPrefix(e.Console, "https://") || len(e.Windows) != 0 {
		t.Errorf("%+v", e)
	}
	for _, r := range Readers() {
		if r.ID() == "github-copilot" {
			t.Error("Copilot has no reader")
		}
	}
}

func TestEveryReaderHasANameAConsoleAndAUniqueID(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Readers() {
		if r.Name() == "" || !strings.HasPrefix(r.Console(), "https://") || seen[r.ID()] {
			t.Errorf("%s: name %q console %q", r.ID(), r.Name(), r.Console())
		}
		seen[r.ID()] = true
	}
}

func TestTheCredentialNeverAppearsInAReportOrAnError(t *testing.T) {
	bodies := []string{`{"five_hour":{"utilization":1}}`, `garbage`, `{"error":"` + secret + `"}`}
	for _, code := range []int{200, 401, 500} {
		for _, b := range bodies {
			s := serve(t, code, b, nil)
			rep, err := read(t, claudeAt(t, s.URL), secret)
			dump, _ := json.Marshal(rep)
			text := string(dump)
			if err != nil {
				text += err.Error()
			}
			if strings.Contains(text, secret) {
				t.Errorf("HTTP %d %q leaks the credential", code, b)
			}
		}
	}
}
