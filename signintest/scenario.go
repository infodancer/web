package signintest

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// webauth's own pages, the same for every site.
const (
	confirmButton  = "Confirm my email" // opening the emailed link only shows this
	verifiedText   = "has been verified"
	continueButton = "Continue to "

	registerTab      = `label[for="tab-register"]`
	registerName     = `#register-form input[name="name"]`
	registerEmail    = `#reg-email`
	registerPassword = `#reg-password`
	registerConfirm  = `#reg-confirm`
	registerSubmit   = `#register-form button[type="submit"]`

	signinEmail    = `#panel-signin input[name="email"]`
	signinPassword = `#signin-password`
	signinSubmit   = `#panel-signin button[type="submit"]`

	consentApprove = `button[name="approve"]`

	mailTimeout = 90 * time.Second
)

// verifyMode is how the new user comes back after opening the emailed link.
type verifyMode string

const (
	// sameBrowser opens the link where the user is signed in, and returns
	// through the provider's "Continue" button.
	sameBrowser verifyMode = "same-browser"
	// otherDevice opens it in a different browser. Back on the site, the user
	// signs in afresh from the gate, if the site has one.
	otherDevice verifyMode = "other-device"
)

type account struct{ name, email, password string }

// scenario is one run of the lifecycle: a new person signs up, is held at the
// email gate, verifies, is let through, signs out, and signs back in from a
// clean browser.
type scenario struct {
	site    Site
	target  Target
	mode    verifyMode
	account account
	pass    string // value for the challenge cookie, if any
	mail    mailbox
	browser *browser
	report  *report
	// minFill is how long to stay on the register form: the provider refuses
	// one submitted faster than a person could.
	minFill time.Duration

	consents int
}

func (s *scenario) at(path string) string { return s.target.URL + path }

func (s *scenario) onSite(raw string) bool {
	return raw == s.target.URL || strings.HasPrefix(raw, s.target.URL+"/")
}

func (s *scenario) checkChallenge(p *page) error {
	path := p.challengedPath()
	if path == "" {
		return nil
	}
	why := "SIGNIN_TEST_CHALLENGE_PASS is not set"
	if s.pass != "" {
		why = "SIGNIN_TEST_CHALLENGE_PASS is set but was not accepted"
	}
	return fmt.Errorf("%s was replaced by a challenge for browsers like this one: %s", path, why)
}

// settle waits out the trip through the provider and back, until the browser
// is on the site and arrived agrees. If the provider stops to ask for consent
// it is given, unless this deployment should never be asked.
func (s *scenario) settle(p *page, arrived func() (bool, error)) error {
	approved := ""
	return p.waitFor(settleTimeout, "did not get back to the site", func() (bool, error) {
		if err := s.checkChallenge(p); err != nil {
			return false, &stopError{err}
		}
		here := p.url()
		if s.onSite(here) {
			if arrived == nil {
				return eval[bool](p, `document.readyState === "complete"`)
			}
			return arrived()
		}
		ask, err := p.has(consentApprove)
		if err != nil || !ask || here == approved {
			return false, err
		}
		s.consents++
		if !s.target.Consent {
			return false, &stopError{errors.New("the provider asked for consent; a trusted client should sign in without it")}
		}
		approved = here
		return false, p.click(consentApprove)
	})
}

func (s *scenario) openSignIn(p *page) error {
	if err := p.open(s.at(s.site.Paths.Login)); err != nil {
		return err
	}
	return p.waitFor(actionTimeout, "did not reach the provider", func() (bool, error) {
		return strings.HasPrefix(p.url(), s.site.Provider.URL+"/"), nil
	})
}

func (s *scenario) register(p *page) error {
	if err := p.click(registerTab); err != nil {
		return err
	}
	for _, f := range [][2]string{
		{registerName, s.account.name}, {registerEmail, s.account.email},
		{registerPassword, s.account.password}, {registerConfirm, s.account.password},
	} {
		if err := p.fill(f[0], f[1]); err != nil {
			return err
		}
	}
	time.Sleep(s.minFill)
	if err := p.click(registerSubmit); err != nil {
		return err
	}
	return s.settle(p, nil)
}

func (s *scenario) signIn(p *page) error {
	if err := s.openSignIn(p); err != nil {
		return err
	}
	if err := p.fill(signinEmail, s.account.email); err != nil {
		return err
	}
	if err := p.fill(signinPassword, s.account.password); err != nil {
		return err
	}
	if err := p.click(signinSubmit); err != nil {
		return err
	}
	return s.settle(p, nil)
}

// expectSignedIn opens the page only a signed-in user gets. verified says what
// a site with an email gate should be telling them.
func (s *scenario) expectSignedIn(p *page, verified bool) error {
	if err := p.open(s.at(s.site.Paths.Account)); err != nil {
		return err
	}
	if u, err := url.Parse(p.url()); err != nil || !s.onSite(u.String()) || u.Path != s.site.Paths.Account {
		return fmt.Errorf("not signed in: sent to %s", withoutQuery(p.url()))
	}
	if s.site.Text.Account != "" {
		if err := p.expectText(s.site.Text.Account); err != nil {
			return err
		}
	}
	if err := p.expectNav(s.site.Text.SignedIn); err != nil {
		return err
	}
	if s.site.Paths.Gated == "" {
		return nil
	}
	if verified {
		return p.expectNoText(s.site.Text.Unverified)
	}
	return p.expectText(s.site.Text.Unverified)
}

func (s *scenario) expectGate(p *page, open bool) error {
	if err := p.open(s.at(s.site.Paths.Gated)); err != nil {
		return err
	}
	if !open {
		return p.expectText(s.site.Text.Gate)
	}
	if err := p.expectText(s.site.Text.GateOpen); err != nil {
		return err
	}
	return p.expectNoText(s.site.Text.Gate)
}

// confirmEmail opens the emailed link, which must change nothing by itself
// because mail scanners open links too, and presses the button that does.
func (s *scenario) confirmEmail(p *page, link string) error {
	if err := p.open(link); err != nil {
		return err
	}
	if err := p.expectNoText(verifiedText); err != nil {
		return err
	}
	if err := p.press(confirmButton); err != nil {
		return err
	}
	return p.expectText(verifiedText)
}

func (s *scenario) signOut(p *page) error {
	if err := p.open(s.at(s.site.Paths.Logout)); err != nil {
		return err
	}
	if s.site.Text.SignOutConfirm != "" {
		if err := p.press(s.site.Text.SignOutConfirm); err != nil {
			return err
		}
		// The button posts a form. Wait for the answer, or opening the next
		// page could cancel it.
		if err := p.expectNav(s.site.Text.SignedOut); err != nil {
			return err
		}
	}
	if err := p.open(s.at("/")); err != nil {
		return err
	}
	if err := p.expectNav(s.site.Text.SignedOut); err != nil {
		return err
	}
	return p.expectNoNav(s.site.Text.SignedIn)
}

func (s *scenario) run(ctx context.Context) error {
	p, err := s.browser.newPage()
	if err != nil {
		return err
	}
	defer p.close()
	if s.pass != "" && s.site.Provider.ChallengeCookie != "" {
		if err := p.setCookie(s.site.Provider.ChallengeCookie, s.pass, s.site.Provider.registerURL()); err != nil {
			return err
		}
	}
	gate := s.site.Paths.Gated != ""
	r := s.report

	r.step(p, "open sign-in", func() error { return s.openSignIn(p) })
	r.step(p, "register a new account", func() error { return s.register(p) })
	if gate {
		r.step(p, "signed in, and told to verify", func() error { return s.expectSignedIn(p, false) })
		r.step(p, "verified-only page is gated", func() error { return s.expectGate(p, false) })
	} else {
		r.step(p, "signed in", func() error { return s.expectSignedIn(p, false) })
	}

	var link string
	r.step(p, "verification email was sent", func() error {
		mctx, cancel := context.WithTimeout(ctx, mailTimeout)
		defer cancel()
		m, err := s.mail.waitForLink(mctx, s.account.email)
		if err != nil {
			return err
		}
		link = m.link
		r.note("%q from %s", m.subject, m.from)
		return nil
	})

	if s.mode == sameBrowser {
		r.step(p, "open the emailed link and confirm", func() error { return s.confirmEmail(p, link) })
	} else {
		r.step(p, "verify in a different browser", func() error {
			other, err := s.browser.newPage()
			if err != nil {
				return err
			}
			defer other.close()
			return s.confirmEmail(other, link)
		})
	}

	switch {
	case s.mode == sameBrowser && s.target.ContinueHere:
		r.step(p, "continue back to the site", func() error {
			if err := p.press(continueButton); err != nil {
				return err
			}
			return s.settle(p, nil)
		})
	case s.mode == sameBrowser:
		r.step(p, "continue button points at the primary site", func() error {
			_, href, err := p.control(continueButton)
			if err != nil {
				return err
			}
			// The provider adds a query of its own.
			if withoutQuery(href) != s.site.ContinueURL {
				return fmt.Errorf("it points at %s, want %s", withoutQuery(href), s.site.ContinueURL)
			}
			r.note("not pressed: it leads to a different deployment")
			return nil
		})
	}
	if gate && (s.mode == otherDevice || !s.target.ContinueHere) {
		r.step(p, "still gated until the account is refreshed", func() error { return s.expectGate(p, false) })
		r.step(p, "refresh the account from the gate", func() error {
			if err := p.press(s.site.Text.Refresh); err != nil {
				return err
			}
			return s.settle(p, func() (bool, error) {
				text, err := p.text()
				return strings.Contains(text, s.site.Text.GateOpen), err
			})
		})
	}

	if gate {
		r.step(p, "no longer told to verify", func() error { return s.expectSignedIn(p, true) })
		r.step(p, "verified-only page is open", func() error { return s.expectGate(p, true) })
	} else {
		r.step(p, "still signed in", func() error { return s.expectSignedIn(p, true) })
	}
	if s.site.Paths.Notifications != "" {
		r.step(p, "notification bell is live", func() error { return s.expectBell(p) })
	}
	r.step(p, "sign out", func() error { return s.signOut(p) })
	if r.err != nil {
		return r.err
	}

	// A clean browser has no session at the provider, so this uses the password
	// form and not single sign-on.
	fresh, err := s.browser.newPage()
	if err != nil {
		return err
	}
	defer fresh.close()
	r.step(fresh, "sign in from a clean browser", func() error { return s.signIn(fresh) })
	r.step(fresh, "signed in as before", func() error { return s.expectSignedIn(fresh, true) })
	r.step(fresh, "sign out again", func() error { return s.signOut(fresh) })
	return r.err
}

func (s *scenario) expectBell(p *page) error {
	if ok, err := p.has(s.site.Text.BellSelector); err != nil {
		return err
	} else if !ok {
		return errors.New("no bell in the navigation")
	}
	if muted, err := p.has(s.site.Text.BellMutedSelector); err != nil {
		return err
	} else if muted {
		return errors.New("the bell is muted")
	}
	if err := p.open(s.at(s.site.Paths.Notifications)); err != nil {
		return err
	}
	return p.expectText(s.site.Text.Notifications)
}
