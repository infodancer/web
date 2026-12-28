package signintest

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func TestAddress(t *testing.T) {
	email, err := newAddress("me@example.com", "acme", testTime)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(email, "me+signin-test-acme-20260102030405-") || !strings.HasSuffix(email, "@example.com") || !isThrowaway(email) {
		t.Errorf("got %q", email)
	}
	for _, real := range []string{
		"", "me@example.com", "me+signin-test@example.com", "me+signin-test-acme@example.com",
		"me+signin-test-acme-20260102030405-abc", "x" + email + " y", email + "\nme@example.com",
	} {
		if isThrowaway(real) {
			t.Errorf("%q would be deleted", real)
		}
	}
}

func TestValidate(t *testing.T) {
	w := newWorld(t)
	w.gate = true
	if err := w.profile().validate(); err != nil {
		t.Fatalf("a complete profile: %v", err)
	}
	for want, breakIt := range map[string]func(*Site){
		"Name":               func(s *Site) { s.Name = "Acme Co" },
		"DefaultTarget":      func(s *Site) { s.DefaultTarget = "nope" },
		"origin with no":     func(s *Site) { s.Provider.URL += "/" },
		"Text.Gate is empty": func(s *Site) { s.Text.Gate = "" },
		"Paths.Login":        func(s *Site) { s.Paths.Login = "" },
	} {
		s := w.profile()
		breakIt(&s)
		if err := s.validate(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want an error about %q, got %v", want, err)
		}
	}
}

func TestVerifyLinkBelongsToTheTenant(t *testing.T) {
	re := Provider{URL: "https://id.example.com", Tenant: "acme"}.verifyLink()
	if got := re.FindString(`<a href="https://id.example.com/t/acme/verify-email?token=aB_-9">`); got != "https://id.example.com/t/acme/verify-email?token=aB_-9" {
		t.Errorf("got %q", got)
	}
	for _, other := range []string{
		"https://id.example.com/t/other/verify-email?token=a", "https://idXexample.com/t/acme/verify-email?token=a",
	} {
		if re.MatchString(other) {
			t.Errorf("matched %q", other)
		}
	}
}

func TestWithoutQuery(t *testing.T) {
	if got := withoutQuery("https://u:p@id.example.com/verify?token=secret#x"); got != "https://id.example.com/verify" {
		t.Errorf("got %q", got)
	}
}

// The body of a message is unreadable for a moment after it is listed.
func TestMailIsPolledUntilReadable(t *testing.T) {
	details := 0
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Postmark-Server-Token") != "tok" {
			rw.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/details") {
			if details++; details == 1 {
				rw.WriteHeader(http.StatusUnprocessableEntity)
				return
			}
			_, _ = rw.Write([]byte(`{"TextBody":"go to https://id.example.com/t/acme/verify-email?token=abc now","Subject":"Verify","From":"a@example.com"}`))
			return
		}
		if got := r.FormValue("recipient"); got != "me+x@example.com" {
			t.Errorf("asked for mail to %q", got)
		}
		_, _ = rw.Write([]byte(`{"Messages":[{"MessageID":"1"}]}`))
	}))
	defer srv.Close()
	re := Provider{URL: "https://id.example.com", Tenant: "acme"}.verifyLink()
	p := &postmark{base: srv.URL, token: "tok", poll: time.Millisecond}
	m, err := p.waitForLink(t.Context(), "me+x@example.com", re)
	if err != nil || m.link != "https://id.example.com/t/acme/verify-email?token=abc" || m.subject != "Verify" {
		t.Errorf("got %+v, %v", m, err)
	}

	p.token = "wrong"
	if _, err := p.waitForLink(t.Context(), "me+x@example.com", re); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("a refused token should fail at once, got %v", err)
	}

	p.token = "tok"
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	other := Provider{URL: "https://id.example.com", Tenant: "other"}.verifyLink()
	if _, err := p.waitForLink(ctx, "me+x@example.com", other); err == nil || !strings.Contains(err.Error(), "1 seen") {
		t.Errorf("want a timeout that counts the message, got %v", err)
	}
}

// fakeHost puts stand-ins for ssh, sudo, curl and docker on PATH, so the real
// scripts run in a real bash. ssh joins its arguments for a shell, as it does.
func fakeHost(t *testing.T) (Host, func() string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/bash\n"+body), 0o700); err != nil { //nolint:gosec // it has to be executable
			t.Fatal(err)
		}
	}
	write("ssh", `while [ "$1" = -o ]; do shift 2; done; shift; exec bash -c "$*"`)
	write("sudo", `exec "$@"`)
	write("curl", `echo "curl $*" | sed 's#/dev/fd/[0-9]*#FD#' >> `+log+`
for ((i=1;i<=$#;i++)); do [ "${!i}" = -K ] && { j=$((i+1)); grep -q 'Bearer admin-secret"' "${!j}" || exit 22; }; done
case "$*" in *DELETE*) printf 204 ;; *) cat `+filepath.Join(dir, "users.json")+` ;; esac`)
	write("docker", `echo "docker $*" >> `+log+`; case "$2" in gone) exit 3 ;; broken) exit 1 ;; esac`)
	files := map[string]string{
		"users.json":  `[{"id":"u1","email":"real@example.com"},{"id":"u2","email":"me+signin-test-acme-20260102030405-abc@example.com"}]`,
		"config.toml": "[server]\n  admin_token = \"admin-secret\"\n",
		"mail.env":    "OTHER=x\nMAIL_TOKEN=mail-secret\n",
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	h := Host{
		SSH: "op@host", MailEnvFile: filepath.Join(dir, "mail.env"), MailTokenVar: "MAIL_TOKEN",
		ProviderConfig: filepath.Join(dir, "config.toml"), AdminURL: "http://127.0.0.1:1",
		DeleteUser: []string{"/app/server", "delete-user", "--email"},
	}
	return h, func() string {
		b, _ := os.ReadFile(log) //nolint:gosec // the test's own file
		return string(b)
	}
}

func TestHostScripts(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("the host's scripts need python3")
	}
	const mine = "me+signin-test-acme-20260102030405-abc@example.com"
	h, log := fakeHost(t)

	if got, err := h.mailToken(t.Context()); err != nil || got != "mail-secret" {
		t.Errorf("mail token: %q, %v", got, err)
	}
	if got, err := h.leftovers(t.Context(), "acme"); err != nil || len(got) != 1 || got[0] != mine {
		t.Errorf("leftovers: %v, %v", got, err)
	}

	out, err := h.remove(t.Context(), "acme", mine, []string{"web", "gone"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "provider: deleted user u2\nweb: deleted\ngone: no such user"; out != want {
		t.Errorf("got %q, want %q", out, want)
	}
	if want := "docker exec web /app/server delete-user --email " + mine; !strings.Contains(log(), want) {
		t.Errorf("no %q in:\n%s", want, log())
	}
	if strings.Contains(log(), "u1") || strings.Contains(log(), "admin-secret") {
		t.Errorf("a real user or the admin token appears in the commands run:\n%s", log())
	}

	if _, err := h.remove(t.Context(), "acme", mine, []string{"broken"}); err == nil || !strings.Contains(err.Error(), "delete failed") {
		t.Errorf("a failed delete was not reported: %v", err)
	}
	before := log()
	if _, err := h.remove(t.Context(), "acme", "real@example.com", nil); err == nil {
		t.Error("agreed to delete a real account")
	}
	if _, err := h.run(t.Context(), withPattern(cleanupScript), "real@example.com", "acme", h.ProviderConfig, h.AdminURL, "1", "x"); err == nil {
		t.Error("the script itself agreed to delete a real account")
	}
	for _, arg := range []string{"a;id", "$(id)", "a b", "`id`", "a\nb", ""} {
		if out, err := h.run(t.Context(), "true", arg); err == nil || !strings.Contains(err.Error(), "refusing") {
			t.Errorf("passed %q to the host: %q, %v", arg, out, err)
		}
	}
	if log() != before {
		t.Errorf("a refused request still ran something:\n%s", strings.TrimPrefix(log(), before))
	}
}
