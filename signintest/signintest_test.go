package signintest

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// CI runners commonly forbid the unprivileged namespaces Chrome's sandbox is
// built from, and Chrome then refuses to start. These tests only load pages
// from the stand-in on this machine, so they can go without it there. The
// switch is in a test file because a live run must not have one.
func init() {
	if os.Getenv("CI") != "" {
		launchOptions = append(launchOptions, chromedp.NoSandbox)
	}
}

// needChrome skips a test on a machine with no Chrome to drive. One that is
// installed but does not start is a failure, not a skip.
func needChrome(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("drives a browser")
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "chrome", "headless-shell"} {
		if _, err := exec.LookPath(name); err == nil {
			return
		}
	}
	t.Skip("no Chrome on this machine")
}

func (w *world) run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	t.Setenv(envMailbox, "me@example.com")
	var out bytes.Buffer
	c := command{site: w.profile(), backend: w, out: &out, mail: func(string) mailbox { return w }}
	code := c.main(t.Context(), append([]string{"--out", t.TempDir()}, args...))
	return code, out.String()
}

func TestLifecycle(t *testing.T) {
	needChrome(t)
	for _, tc := range []struct {
		name          string
		gate, consent bool
		args          []string
		steps         string
		want, notWant []string
	}{
		{
			name: "gate, same browser", gate: true, steps: "passed: 14/14 steps, consent page shown 0 time(s)",
			want: []string{"continue back to the site", "notification bell is live"}, notWant: []string{"refresh the account"},
		},
		{
			name: "gate, other device", gate: true, args: []string{"--verify", "other-device"}, steps: "passed: 15/15 steps",
			want: []string{"verify in a different browser", "refresh the account from the gate"},
		},
		{
			name: "gate, deployment the button does not lead to, consent", gate: true, consent: true, args: []string{"--target", "test"},
			steps: "passed: 16/16 steps, consent page shown 2 time(s)",
			want:  []string{"continue button points at the primary site", "not pressed"}, notWant: []string{"continue back to the site"},
		},
		{
			name: "no gate, same browser", steps: "passed: 11/11 steps",
			want: []string{"still signed in"}, notWant: []string{"gated", "bell", "told to verify"},
		},
		{name: "no gate, other device", args: []string{"--verify", "other-device"}, steps: "passed: 10/10 steps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.gate, w.consent = tc.gate, tc.consent
			code, out := w.run(t, tc.args...)
			if code != 0 || !strings.Contains(out, tc.steps) {
				t.Fatalf("exit %d, want 0 and %q:\n%s", code, tc.steps, out)
			}
			for _, s := range tc.want {
				if !strings.Contains(out, s) {
					t.Errorf("output lacks %q:\n%s", s, out)
				}
			}
			for _, s := range tc.notWant {
				if strings.Contains(out, s) {
					t.Errorf("output has %q:\n%s", s, out)
				}
			}
			if strings.Contains(out, "no screenshot") {
				t.Errorf("a step has no screenshot:\n%s", out)
			}
			if len(w.removed) != 1 || len(w.users) != 0 {
				t.Errorf("removed %v, left %v", w.removed, w.users)
			}
		})
	}
}

// A run that fails has to say where, and still has to clean up.
func TestFailuresAreFoundAndCleanedUp(t *testing.T) {
	needChrome(t)
	for _, tc := range []struct {
		name string
		pass string
		set  func(*world)
		want string
	}{
		{name: "challenged without a pass", set: func(w *world) { w.challenge = true }, want: "SIGNIN_TEST_CHALLENGE_PASS is not set"},
		{name: "challenged with the wrong pass", pass: strings.Repeat("b2", 32), set: func(w *world) { w.challenge = true }, want: "set but was not accepted"},
		{name: "email never arrives", set: func(w *world) { w.sleepyMail = true }, want: "stopped at: verification email was sent"},
		{name: "sign-out does nothing", set: func(w *world) { w.stickyLogin = true }, want: "stopped at: sign out"},
		{name: "account cannot be deleted", set: func(w *world) { w.undeletable = true }, want: "the user is still there"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			tc.set(w)
			if w.stickyLogin { // it is found by waiting for a page that never comes
				defer func(d time.Duration) { actionTimeout = d }(actionTimeout)
				actionTimeout = 3 * time.Second
			}
			t.Setenv(envPass, tc.pass)
			code, out := w.run(t)
			if code != 1 || !strings.Contains(out, tc.want) {
				t.Fatalf("exit %d, want 1 and %q:\n%s", code, tc.want, out)
			}
			if len(w.removed) != 1 {
				t.Errorf("cleanup ran %d times, want once", len(w.removed))
			}
		})
	}
	t.Run("continue button leads somewhere else", func(t *testing.T) {
		w := newWorld(t)
		site := w.profile()
		site.ContinueURL = w.siteURL() + "/elsewhere"
		t.Setenv(envMailbox, "me@example.com")
		var out bytes.Buffer
		c := command{site: site, backend: w, out: &out, mail: func(string) mailbox { return w }}
		if code := c.main(t.Context(), []string{"--target", "test", "--out", t.TempDir()}); code != 1 || !strings.Contains(out.String(), "/elsewhere") {
			t.Fatalf("exit %d:\n%s", code, out.String())
		}
	})
	t.Run("consent from a trusted deployment", func(t *testing.T) {
		w := newWorld(t)
		site := w.profile() // taken before consent is on, so it is not expected
		w.consent = true
		t.Setenv(envMailbox, "me@example.com")
		var out bytes.Buffer
		c := command{site: site, backend: w, out: &out, mail: func(string) mailbox { return w }}
		if code := c.main(t.Context(), []string{"--out", t.TempDir()}); code != 1 || !strings.Contains(out.String(), "a trusted client should sign in without it") {
			t.Fatalf("exit %d:\n%s", code, out.String())
		}
	})
}

// The pass opens the register page and is sent nowhere else, and the run does
// not leave it in the environment for Chrome to inherit, or print it.
func TestChallengePassStaysWhereItBelongs(t *testing.T) {
	needChrome(t)
	w := newWorld(t)
	w.challenge = true
	t.Setenv(envPass, testPass)
	code, out := w.run(t)
	if code != 0 {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	want := []string{strings.TrimPrefix(w.provider.URL, "http://") + "/t/" + testTenant + "/register"}
	if !slices.Equal(w.sawPass, want) {
		t.Errorf("the pass was sent to %v, want only %v", w.sawPass, want)
	}
	if strings.Contains(out, testPass) {
		t.Error("the pass was printed")
	}
	if _, set := os.LookupEnv(envPass); set {
		t.Error("the pass is still in the environment")
	}
}

func TestInterruptedRunStillCleansUp(t *testing.T) {
	needChrome(t)
	w := newWorld(t)
	t.Setenv(envMailbox, "me@example.com")
	ctx, cancel := context.WithCancel(t.Context())
	var out bytes.Buffer
	c := command{site: w.profile(), backend: w, out: &out, mail: func(string) mailbox { return interrupting{w, cancel} }}
	if code := c.main(ctx, []string{"--out", t.TempDir()}); code != 1 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	if len(w.removed) != 1 || len(w.users) != 0 {
		t.Errorf("removed %v, left %v:\n%s", w.removed, w.users, out.String())
	}
}

type interrupting struct {
	mailbox
	cancel context.CancelFunc
}

func (i interrupting) waitForLink(ctx context.Context, to string) (message, error) {
	i.cancel()
	return i.mailbox.waitForLink(ctx, to)
}

func TestRefusesToStart(t *testing.T) {
	w := newWorld(t)
	for _, tc := range []struct {
		name, mailbox, pass, want string
		args                      []string
	}{
		{name: "no mailbox", want: "set SIGNIN_TEST_MAILBOX"},
		{name: "tagged mailbox", mailbox: "me+x@example.com", want: "set SIGNIN_TEST_MAILBOX"},
		{name: "malformed pass", mailbox: "me@example.com", pass: "not hex; x=y", want: "must be 64 hex characters"}, //nolint:gosec // not a credential
		{name: "unknown target", mailbox: "me@example.com", args: []string{"--target", "staging"}, want: `no target "staging" (have: prod, test)`},
		{name: "unknown verify mode", mailbox: "me@example.com", args: []string{"--verify", "never"}, want: "--verify is"},
		{name: "stray argument", mailbox: "me@example.com", args: []string{"prod"}, want: "unexpected argument"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(envMailbox, tc.mailbox)
			t.Setenv(envPass, tc.pass)
			var out bytes.Buffer
			c := command{site: w.profile(), backend: w, out: &out}
			if code := c.main(t.Context(), tc.args); code != 2 || !strings.Contains(out.String(), tc.want) {
				t.Errorf("exit %d, output %q, want 2 and %q", code, out.String(), tc.want)
			}
			if tc.pass != "" && strings.Contains(out.String(), tc.pass) {
				t.Error("the pass was printed")
			}
			if len(w.removed) != 0 {
				t.Error("cleanup ran for a run that never started")
			}
		})
	}
}

func TestSweep(t *testing.T) {
	w := newWorld(t)
	email, err := newAddress("me@example.com", "acme", testTime)
	if err != nil {
		t.Fatal(err)
	}
	w.users[email] = "x"
	for _, want := range []string{email, "no leftover test users"} {
		var out bytes.Buffer
		c := command{site: w.profile(), backend: w, out: &out}
		if code := c.main(t.Context(), []string{"--sweep"}); code != 0 || !strings.Contains(out.String(), want) {
			t.Fatalf("exit %d, want %q:\n%s", code, want, out.String())
		}
	}
}

func TestScreenshotsArePrivate(t *testing.T) {
	dir, err := screenshotDir(filepath.Join(t.TempDir(), "shots"), "acme")
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Errorf("mode %v, want 0700", info.Mode().Perm())
	}
}
