package signintest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	testTenant = "acme"
	testPass   = "a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1a1"
)

// world is a provider and a site small enough to read, with the pages, the
// redirects and the cookies of the real ones. The provider answers on
// 127.0.0.1 and the site on localhost, so the browser keeps their cookies
// apart as it would for two real hosts.
type world struct {
	provider, site, other *httptest.Server

	mu       sync.Mutex
	verified map[string]bool // email -> verified, at the provider
	users    map[string]string
	atSite   map[string]bool // email -> verified, as the site last heard
	removed  []string
	sawPass  []string // requests that carried the challenge cookie

	// Faults and shapes, set before a run.
	challenge   bool // guard the register page
	consent     bool // ask for consent after sign-in
	gate        bool // the site has an email gate, a bell and a sign-out page
	stickyLogin bool // signing out does nothing
	sleepyMail  bool // the email never arrives
	undeletable bool
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{verified: map[string]bool{}, users: map[string]string{}, atSite: map[string]bool{}}
	w.provider = httptest.NewServer(w.spy(w.providerMux()))
	w.site = httptest.NewServer(w.spy(w.siteMux()))
	w.other = httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(func() { w.provider.Close(); w.site.Close(); w.other.Close() })
	return w
}

func (w *world) spy(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if _, err := r.Cookie("pass"); err == nil {
			w.mu.Lock()
			w.sawPass = append(w.sawPass, r.Host+r.URL.Path)
			w.mu.Unlock()
		}
		next.ServeHTTP(rw, r)
	})
}

func (w *world) siteURL() string { return strings.Replace(w.site.URL, "127.0.0.1", "localhost", 1) }

func show(rw http.ResponseWriter, format string, a ...any) {
	rw.Header().Set("Content-Type", "text/html")
	_, _ = fmt.Fprintf(rw, "<!doctype html><body>"+format, a...)
}

func who(r *http.Request) string {
	c, err := r.Cookie("who")
	if err != nil {
		return ""
	}
	v, _ := url.QueryUnescape(c.Value)
	return v
}

func become(rw http.ResponseWriter, email string) {
	setWho(rw, url.QueryEscape(email), 3600)
}

func setWho(rw http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(rw, &http.Cookie{
		Name: "who", Value: value, Path: "/", MaxAge: maxAge,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, // Chrome treats localhost as secure
	})
}

func (w *world) providerMux() http.Handler {
	mux, base := http.NewServeMux(), "/t/"+testTenant
	back := func(rw http.ResponseWriter, r *http.Request, email string) {
		if w.consent {
			show(rw, `<h1>Authorize access</h1><form method="post" action="%s/consent"><button name="approve">Allow</button></form>`, base)
			return
		}
		http.Redirect(rw, r, w.siteURL()+"/callback?email="+url.QueryEscape(email), http.StatusSeeOther)
	}
	mux.HandleFunc("GET "+base+"/authorize", func(rw http.ResponseWriter, r *http.Request) {
		if email := who(r); email != "" {
			back(rw, r, email)
			return
		}
		show(rw, `<style>#panel-register{display:none} #tab-register:checked~#panel-register{display:block}</style>
<input type="radio" name="tab" id="tab-signin" checked><input type="radio" name="tab" id="tab-register">
<label for="tab-signin">Sign in</label><label for="tab-register">Create account</label>
<div id="panel-signin"><form method="post" action="%[1]s/login"><input name="email"><input type="password" id="signin-password" name="password"><button type="submit">Sign in</button></form></div>
<div id="panel-register"><form id="register-form" method="post" action="%[1]s/register"><input name="name"><input id="reg-email" name="email"><input type="password" id="reg-password" name="password"><input type="password" id="reg-confirm" name="confirm"><button type="submit">Create</button></form></div>`, base)
	})
	mux.HandleFunc("POST "+base+"/register", func(rw http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("pass"); w.challenge && (err != nil || c.Value != testPass) {
			rw.Header().Set("Cf-Mitigated", "challenge")
			rw.WriteHeader(http.StatusForbidden)
			show(rw, "Verify you are human")
			return
		}
		email := r.PostFormValue("email")
		if r.PostFormValue("name") == "" || r.PostFormValue("password") != r.PostFormValue("confirm") {
			http.Error(rw, "bad form", http.StatusBadRequest)
			return
		}
		w.mu.Lock()
		w.users[email] = r.PostFormValue("password")
		w.mu.Unlock()
		become(rw, email)
		back(rw, r, email)
	})
	mux.HandleFunc("POST "+base+"/login", func(rw http.ResponseWriter, r *http.Request) {
		email := r.PostFormValue("email")
		w.mu.Lock()
		ok := w.users[email] != "" && w.users[email] == r.PostFormValue("password")
		w.mu.Unlock()
		if !ok {
			show(rw, "wrong password")
			return
		}
		become(rw, email)
		back(rw, r, email)
	})
	mux.HandleFunc("POST "+base+"/consent", func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, w.siteURL()+"/callback?email="+url.QueryEscape(who(r)), http.StatusSeeOther)
	})
	mux.HandleFunc("GET "+base+"/verify-email", func(rw http.ResponseWriter, r *http.Request) {
		show(rw, `<form method="post"><input type="hidden" name="token" value=%q><button>Confirm my email</button></form>`, r.FormValue("token"))
	})
	mux.HandleFunc("POST "+base+"/verify-email", func(rw http.ResponseWriter, _ *http.Request) {
		w.mu.Lock()
		for email := range w.users {
			w.verified[email] = true
		}
		w.mu.Unlock()
		show(rw, `Your address has been verified. <a href="%s/login?iss=acme">Continue to Acme</a>`, w.siteURL())
	})
	return mux
}

func (w *world) siteMux() http.Handler {
	mux := http.NewServeMux()
	nav := func(r *http.Request) string {
		if who(r) == "" {
			return `<nav><a href="/login">Sign in</a></nav>`
		}
		return `<nav><i class="bell"></i><details><summary>Me</summary><a href="/logout">Sign out</a></details></nav>`
	}
	known := func(r *http.Request) bool {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.atSite[who(r)]
	}
	mux.HandleFunc("GET /{$}", func(rw http.ResponseWriter, r *http.Request) { show(rw, "%s<h1>Acme</h1>", nav(r)) })
	mux.HandleFunc("GET /login", func(rw http.ResponseWriter, r *http.Request) {
		http.Redirect(rw, r, w.provider.URL+"/t/"+testTenant+"/authorize", http.StatusFound)
	})
	mux.HandleFunc("GET /callback", func(rw http.ResponseWriter, r *http.Request) {
		email := r.FormValue("email")
		w.mu.Lock()
		w.atSite[email] = w.verified[email]
		w.mu.Unlock()
		become(rw, email)
		http.Redirect(rw, r, "/members", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /members", func(rw http.ResponseWriter, r *http.Request) {
		if who(r) == "" {
			http.Redirect(rw, r, "/login", http.StatusSeeOther)
			return
		}
		banner := ""
		if w.gate && !known(r) {
			banner = "Please verify your address."
		}
		show(rw, "%s<h1>Members</h1>%s", nav(r), banner)
	})
	mux.HandleFunc("GET /gated", func(rw http.ResponseWriter, r *http.Request) {
		if known(r) {
			show(rw, "%sWelcome in", nav(r))
			return
		}
		show(rw, `%sVerify first. <a href="/refresh">Refresh your account</a>`, nav(r))
	})
	mux.HandleFunc("GET /refresh", func(rw http.ResponseWriter, _ *http.Request) {
		// Through the provider and back, landing on the gated page.
		show(rw, `<meta http-equiv="refresh" content="0;url=/refreshed">`)
	})
	mux.HandleFunc("GET /refreshed", func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.atSite[who(r)] = w.verified[who(r)]
		w.mu.Unlock()
		http.Redirect(rw, r, "/gated", http.StatusSeeOther)
	})
	mux.HandleFunc("GET /feed", func(rw http.ResponseWriter, r *http.Request) { show(rw, "%sNothing new", nav(r)) })
	out := func(rw http.ResponseWriter, r *http.Request) {
		if !w.stickyLogin {
			setWho(rw, "", -1)
		}
		http.Redirect(rw, r, "/", http.StatusSeeOther)
	}
	mux.HandleFunc("GET /logout", func(rw http.ResponseWriter, r *http.Request) {
		if !w.gate {
			out(rw, r)
			return
		}
		show(rw, `%s<form method="post"><button>Yes, sign out</button></form>`, nav(r))
	})
	mux.HandleFunc("POST /logout", out)
	return mux
}

// profile describes the world as a site would describe itself.
func (w *world) profile() Site {
	s := Site{
		Name: "acme", DefaultTarget: "prod",
		Targets: map[string]Target{
			"prod": {URL: w.siteURL(), Container: "acme", Consent: w.consent, ContinueHere: true},
			"test": {URL: w.siteURL(), Container: "acme-test", Consent: w.consent},
		},
		ContinueURL: w.siteURL() + "/login",
		Paths:       Paths{Login: "/login", Logout: "/logout", Account: "/members"},
		Text:        Text{SignedIn: "Sign out", SignedOut: "Sign in", Account: "Members"},
		Provider:    Provider{URL: w.provider.URL, Tenant: testTenant, ChallengeCookie: "pass"},
	}
	if w.gate {
		s.Paths.Gated, s.Paths.Notifications = "/gated", "/feed"
		s.Text.SignOutConfirm = "Yes, sign out"
		s.Text.Unverified, s.Text.Gate = "Please verify your address.", "Verify first"
		s.Text.GateOpen, s.Text.Refresh = "Welcome in", "Refresh your account"
		s.Text.Notifications, s.Text.BellSelector, s.Text.BellMutedSelector = "Nothing new", ".bell", ".bell-muted"
	}
	return s
}

// The world is also the hosting side and the mailbox.

func (w *world) mailToken(context.Context) (string, error) { return "mail-token", nil }

func (w *world) remove(ctx context.Context, tenant, email string, containers []string) (string, error) {
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if tenant != testTenant || !slices.Equal(containers, []string{"acme", "acme-test"}) || !isThrowaway(email) {
		return "", fmt.Errorf("wrong cleanup request: %s %s %v", tenant, email, containers)
	}
	w.removed = append(w.removed, email)
	if !w.undeletable {
		delete(w.users, email)
	}
	return "deleted", nil
}

func (w *world) leftovers(context.Context, string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return sortedKeys(w.users), nil
}

func (w *world) waitForLink(_ context.Context, to string) (message, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sleepyMail || w.users[to] == "" {
		return message{}, errors.New("no message")
	}
	return message{link: w.provider.URL + "/t/" + testTenant + "/verify-email?token=tok", subject: "Verify", from: "acme"}, nil
}
