package verifygate_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/infodancer/ui"
	"github.com/infodancer/web/verifygate"
)

const issuer = "https://id.example.com/t/acme"

// newGate builds a gate for a viewer that never changes; nil is anonymous.
func newGate(t *testing.T, v *verifygate.Viewer, tweak ...func(*verifygate.Config)) *verifygate.Gate {
	t.Helper()
	cfg := verifygate.Config{
		Viewer: func(*http.Request) (verifygate.Viewer, bool) {
			if v == nil {
				return verifygate.Viewer{}, false
			}
			return *v, true
		},
		Chrome: func(*http.Request) ui.DocumentData {
			return ui.DocumentData{Meta: ui.Meta{SiteName: "Acme"}}
		},
		IssuerURL:   issuer,
		SignInPath:  "/login",
		AccountPath: "/account",
		Logger:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	for _, f := range tweak {
		f(&cfg)
	}
	g, err := verifygate.New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return g
}

var (
	unverified = &verifygate.Viewer{Email: "who@example.com"}
	verified   = &verifygate.Viewer{Email: "who@example.com", Verified: true}
)

func stop(g *verifygate.Gate, r *http.Request) (bool, *httptest.ResponseRecorder) {
	rec := httptest.NewRecorder()
	return g.Stop(rec, r, "write a review"), rec
}

func wantAll(t *testing.T, body string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("missing %q in:\n%s", w, body)
		}
	}
}

func TestStopPassesEveryoneElse(t *testing.T) {
	for name, v := range map[string]*verifygate.Viewer{"anonymous": nil, "verified": verified} {
		t.Run(name, func(t *testing.T) {
			stopped, rec := stop(newGate(t, v), httptest.NewRequest(http.MethodGet, "/add", nil))
			if stopped || rec.Body.Len() != 0 || len(rec.Header()) != 0 {
				t.Errorf("stopped = %v, wrote %v %q", stopped, rec.Header(), rec.Body)
			}
		})
	}
}

func TestStopAnswersUnverified(t *testing.T) {
	stopped, rec := stop(newGate(t, unverified), httptest.NewRequest(http.MethodGet, "/add?book=dune&x=1", nil))
	if !stopped {
		t.Fatal("an unverified viewer got through")
	}
	if rec.Code != http.StatusOK {
		t.Errorf("status = %d", rec.Code)
	}
	if cc := rec.Header().Get("Cache-Control"); !strings.Contains(cc, "private") || !strings.Contains(cc, "no-store") {
		t.Errorf("Cache-Control = %q: the page names an address", cc)
	}
	wantAll(t, rec.Body.String(),
		"<h1>Verify your email first</h1>",
		"To write a review,",
		"<strong>who@example.com</strong>",
		`href="https://id.example.com/t/acme/resend-verification"`,
		`href="/login?return=%2Fadd%3Fbook%3Ddune%26x%3D1"`,
		"Refresh your account",
	)
	if strings.Contains(rec.Body.String(), "<form") {
		t.Error("the page posts to another host")
	}
}

// A blocked POST has no page to come back to.
func TestStopAfterPostReturnsToAccount(t *testing.T) {
	_, rec := stop(newGate(t, unverified), httptest.NewRequest(http.MethodPost, "/add", nil))
	wantAll(t, rec.Body.String(), `href="/login?return=%2Faccount"`)
}

// htmx swaps a response into whatever element asked for it. A whole page
// belongs in the body, wherever the request came from.
func TestStopRetargetsHTMX(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/vote", nil)
	r.Header.Set("HX-Request", "true")
	_, rec := stop(newGate(t, unverified), r)
	if got := rec.Header().Get("HX-Retarget"); got != "body" {
		t.Errorf("HX-Retarget = %q", got)
	}
	if got := rec.Header().Get("HX-Reswap"); got != "innerHTML" {
		t.Errorf("HX-Reswap = %q", got)
	}
	_, rec = stop(newGate(t, unverified), httptest.NewRequest(http.MethodPost, "/vote", nil))
	if rec.Header().Get("HX-Retarget") != "" {
		t.Error("retargeted a plain request")
	}
}

func TestStopEscapes(t *testing.T) {
	g := newGate(t, &verifygate.Viewer{Email: `"><script>alert(1)</script>@example.com`})
	rec := httptest.NewRecorder()
	g.Stop(rec, httptest.NewRequest(http.MethodGet, `/a?q="><script>`, nil), "<b>act</b>")
	for _, bad := range []string{"<script>alert", "<b>act", `?q="><script>`} {
		if strings.Contains(rec.Body.String(), bad) {
			t.Errorf("unescaped %q", bad)
		}
	}
}

// Without an issuer there is nowhere to resend from and no sign-in to repeat.
func TestWithoutIssuer(t *testing.T) {
	g := newGate(t, unverified, func(c *verifygate.Config) { c.IssuerURL = "" })
	stopped, rec := stop(g, httptest.NewRequest(http.MethodGet, "/add", nil))
	if !stopped {
		t.Fatal("no issuer opened the gate")
	}
	body := rec.Body.String()
	wantAll(t, body, "Verify your email first", `href="/account"`)
	if strings.Contains(body, "resend-verification") || strings.Contains(body, "/login?return=") {
		t.Errorf("offers a dead end:\n%s", body)
	}
	if n := g.Notice(httptest.NewRequest(http.MethodGet, "/account", nil)); n != "" {
		t.Errorf("notice = %q", n)
	}
}

func TestWithoutAnAddress(t *testing.T) {
	_, rec := stop(newGate(t, &verifygate.Viewer{}), httptest.NewRequest(http.MethodGet, "/add", nil))
	if body := rec.Body.String(); strings.Contains(body, "<strong></strong>") {
		t.Errorf("names an empty address:\n%s", body)
	}
}

func TestNotice(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/account", nil)
	for name, v := range map[string]*verifygate.Viewer{"anonymous": nil, "verified": verified} {
		if n := newGate(t, v).Notice(r); n != "" {
			t.Errorf("%s viewer is told to verify: %q", name, n)
		}
	}
	g := newGate(t, unverified, func(c *verifygate.Config) { c.NoticeClass = "alert alert-error" })
	wantAll(t, string(g.Notice(r)),
		`class="alert alert-error"`,
		"<strong>Verify your email.</strong>",
		"<strong>who@example.com</strong>",
		issuer+"/resend-verification",
		`href="/login?return=%2Faccount"`,
	)
}

func TestWrites(t *testing.T) {
	served := func(v *verifygate.Viewer, method string) bool {
		ok := false
		next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { ok = true })
		newGate(t, v).Writes("post", next).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, "/q", nil))
		return ok
	}
	for _, m := range []string{"GET", "HEAD", "OPTIONS"} {
		if !served(unverified, m) {
			t.Errorf("%s was stopped", m)
		}
	}
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE", "FROB"} {
		if served(unverified, m) {
			t.Errorf("%s got through", m)
		}
		if !served(verified, m) || !served(nil, m) {
			t.Errorf("%s was stopped for someone else", m)
		}
	}
}

func TestNewRefuses(t *testing.T) {
	good := verifygate.Config{
		Viewer:     func(*http.Request) (verifygate.Viewer, bool) { return verifygate.Viewer{}, false },
		Chrome:     func(*http.Request) ui.DocumentData { return ui.DocumentData{} },
		SignInPath: "/login", AccountPath: "/account",
	}
	if _, err := verifygate.New(good); err != nil {
		t.Fatalf("minimal config: %v", err)
	}
	for name, spoil := range map[string]func(*verifygate.Config){
		"no viewer":         func(c *verifygate.Config) { c.Viewer = nil },
		"no chrome":         func(c *verifygate.Config) { c.Chrome = nil },
		"no sign-in path":   func(c *verifygate.Config) { c.SignInPath = "" },
		"no account path":   func(c *verifygate.Config) { c.AccountPath = "" },
		"sign-in elsewhere": func(c *verifygate.Config) { c.SignInPath = "//evil.example" },
		"account elsewhere": func(c *verifygate.Config) { c.AccountPath = "https://evil.example/" },
		"backslash":         func(c *verifygate.Config) { c.AccountPath = `/\evil.example` },
		"script issuer":     func(c *verifygate.Config) { c.IssuerURL = "javascript:alert(1)" },
		"relative issuer":   func(c *verifygate.Config) { c.IssuerURL = "/t/acme" },
		"issuer with query": func(c *verifygate.Config) { c.IssuerURL = issuer + "?x=1" },
	} {
		cfg := good
		spoil(&cfg)
		if _, err := verifygate.New(cfg); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
