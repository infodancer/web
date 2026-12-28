package signintest

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Site is everything that differs between one site and another.
type Site struct {
	// Name tags the throwaway accounts. Lowercase letters and digits.
	Name string
	// Targets are the site's deployments, by the name --target takes. Cleanup
	// covers all of them on every run: they share one tenant at the provider,
	// which can send a user to a different deployment than they started on.
	Targets map[string]Target
	// DefaultTarget is used when --target is not given.
	DefaultTarget string
	// ContinueURL is where the provider's "Continue" button leads after an
	// address is verified: the tenant's one registered sign-in start.
	ContinueURL string

	Paths    Paths
	Text     Text
	Provider Provider
	Host     Host
}

// Target is one deployment of a site.
type Target struct {
	// URL is the deployment's origin, such as https://example.com.
	URL string
	// Container is the deployment's container on [Site.Host].
	Container string
	// Consent says the provider asks the user to authorize this deployment. A
	// trusted client must never see that page, so one that appears where
	// Consent is false fails the run.
	Consent bool
	// ContinueHere says [Site.ContinueURL] is on this deployment. Where it is
	// not, following the button would create an account somewhere else, so the
	// run checks where it points and does not press it.
	ContinueHere bool
}

// Paths are pages on the site. Gated and Notifications are optional: leave one
// empty if the site has no such page and the steps that use it are skipped.
type Paths struct {
	Login   string // starts a sign-in
	Logout  string
	Account string // only a signed-in user gets this page
	// Gated needs a verified email address. Without one nothing the user can
	// see says whether the site learned the address was verified, so the run
	// checks only the provider's side.
	Gated         string
	Notifications string // reached from the bell in the navigation
}

// Text is what the site's pages say.
type Text struct {
	SignedIn  string // navigation label only a signed-in user has
	SignedOut string // navigation label only a visitor has
	Account   string // on Paths.Account; optional
	// SignOutConfirm is the button on the sign-out page. Empty if signing out
	// takes effect at once.
	SignOutConfirm string

	// Used only with Paths.Gated.
	Unverified string // on Paths.Account until the address is verified
	Gate       string // on Paths.Gated until then
	GateOpen   string // on Paths.Gated afterwards
	Refresh    string // link on the gate that signs the user in afresh

	Notifications string // on Paths.Notifications

	// BellSelector and BellMutedSelector find the notification bell, and the
	// bell in its inert state. Used only with Paths.Notifications.
	BellSelector      string
	BellMutedSelector string
}

// Provider is the webauth tenant the site signs in through.
type Provider struct {
	URL    string // origin, such as https://webauth.example.com
	Tenant string
	// ChallengeCookie names a cookie that lets a request past whatever guards
	// the provider's register page from automated browsers. Its value comes from
	// SIGNIN_TEST_CHALLENGE_PASS. Empty if nothing does.
	ChallengeCookie string
}

func (p Provider) registerURL() string { return p.URL + "/t/" + p.Tenant + "/register" }

// verifyLink matches the link in the verification email.
func (p Provider) verifyLink() *regexp.Regexp {
	return regexp.MustCompile(regexp.QuoteMeta(p.URL+"/t/"+p.Tenant+"/verify-email?token=") + `[A-Za-z0-9_-]+`)
}

var siteName = regexp.MustCompile(`^[a-z0-9]+$`)

func (s Site) validate() error {
	var errs []error
	bad := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }
	if !siteName.MatchString(s.Name) {
		bad("Name %q must be lowercase letters and digits", s.Name)
	}
	if _, ok := s.Targets[s.DefaultTarget]; !ok {
		bad("DefaultTarget %q is not in Targets", s.DefaultTarget)
	}
	for name, t := range s.Targets {
		if !isOrigin(t.URL) {
			bad("target %s: URL %q must be an origin with no path", name, t.URL)
		}
	}
	if !isOrigin(s.Provider.URL) {
		bad("Provider.URL %q must be an origin with no path", s.Provider.URL)
	}
	required := map[string]string{
		"ContinueURL": s.ContinueURL, "Provider.Tenant": s.Provider.Tenant,
		"Paths.Login": s.Paths.Login, "Paths.Logout": s.Paths.Logout, "Paths.Account": s.Paths.Account,
		"Text.SignedIn": s.Text.SignedIn, "Text.SignedOut": s.Text.SignedOut,
	}
	if s.Paths.Gated != "" {
		required["Text.Unverified"] = s.Text.Unverified
		required["Text.Gate"] = s.Text.Gate
		required["Text.GateOpen"] = s.Text.GateOpen
		required["Text.Refresh"] = s.Text.Refresh
	}
	if s.Paths.Notifications != "" {
		required["Text.Notifications"] = s.Text.Notifications
		required["Text.BellSelector"] = s.Text.BellSelector
		required["Text.BellMutedSelector"] = s.Text.BellMutedSelector
	}
	for _, k := range sortedKeys(required) {
		if required[k] == "" {
			bad("%s is empty", k)
		}
	}
	return errors.Join(errs...)
}

// containers lists every deployment's container, in a stable order.
func (s Site) containers() []string {
	var out []string
	for _, name := range sortedKeys(s.Targets) {
		out = append(out, s.Targets[name].Container)
	}
	return out
}

func isOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" &&
		raw == u.Scheme+"://"+u.Host
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func join(names []string) string { return strings.Join(names, ", ") }
