# signintest

Drives a real browser through what a new person does on a site that signs in through webauth: register, verify the emailed address, sign out, and sign back in. It runs against a live deployment, has a real email sent, creates a real account, and deletes it afterwards whether or not the run passed.

A site supplies a profile and a small command. Keep the command in a Go module of its own, so that the browser driver never becomes a dependency of the site's server:

```go
package main

import "github.com/infodancer/web/signintest"

func main() {
	signintest.Main(signintest.Site{
		Name:          "acme",
		DefaultTarget: "test",
		Targets: map[string]signintest.Target{
			"prod": {URL: "https://example.com", Container: "acme", ContinueHere: true},
			"test": {URL: "https://test.example.com", Container: "acme-test", Consent: true},
		},
		ContinueURL: "https://example.com/login",
		Paths:       signintest.Paths{Login: "/login", Logout: "/logout", Account: "/account"},
		Text:        signintest.Text{SignedIn: "Sign out", SignedOut: "Sign in"},
		Provider:    signintest.Provider{URL: "https://id.example.com", Tenant: "acme"},
		Host:        signintest.Host{ /* where the containers and the provider run */ },
	})
}
```

A site with a page that needs a verified address, or with a notification feed, also sets `Paths.Gated` or `Paths.Notifications` and the text that goes with it. Without them those steps are skipped. The fields are documented in [site.go](site.go).

## Running it

```sh
SIGNIN_TEST_MAILBOX=me@example.com go run . --target prod
```

| Flag | Meaning |
|---|---|
| `--target NAME` | Which deployment to test. |
| `--verify same-browser` | Open the emailed link where the user is signed in. The default. |
| `--verify other-device` | Open it in a separate browser, as someone reading mail on a phone would. |
| `--headed` | Show the browser. |
| `--keep` | Leave the account in place. |
| `--sweep` | Only delete accounts left by runs that died. |
| `--out DIR` | Keep the screenshots, one per step. A run that passes otherwise deletes them. |

| Variable | Meaning |
|---|---|
| `SIGNIN_TEST_MAILBOX` | Required. A mailbox that accepts plus-addresses; each run uses `me+signin-test-<site>-<time>-<random>@...`. |
| `SIGNIN_TEST_CHALLENGE_PASS` | 64 hex characters, sent as the cookie `Provider.ChallengeCookie` names. |
| `POSTMARK_SERVER_TOKEN` | Read from the host if it is not set. |

It exits 0 if every step passed and the account is gone, 1 if not, and 2 if the run could not start.

webauth limits how many accounts one address may register in an hour. A long series of runs reaches the limit and then fails at the register step; the screenshot shows the provider saying so.

It needs Chrome, `ssh`, and passwordless `sudo` on the host. The host needs `bash`, `curl`, `python3` and `docker`.

## The challenge cookie

A register page guarded by a challenge for automated browsers stops this one too. If the guard lets through a request with a secret cookie, name the cookie in the profile and put its value in `SIGNIN_TEST_CHALLENGE_PASS`. The browser sends it to the register page and nowhere else. A passing run then says nothing about whether a person gets through the challenge, so check that by hand when the challenge changes.

## What it is careful about

- Cleanup refuses any address without the full test tag, both here and in the script that runs on the host.
- Cleanup covers every deployment in the profile, runs after a failure or an interrupt, and checks afterwards that the account is gone.
- The provider's admin token is used on the host and never leaves it. It is not put on a command line there.
- Values reach the host's shell as arguments, never as part of a script, and anything a shell would interpret is refused.
- The two secrets are taken out of the environment before Chrome starts, and links are logged without their query.

## Tests

`go test ./...` runs the whole scenario in headless Chrome against a small stand-in provider and site. It touches no real deployment. Those tests are skipped where Chrome is not installed. Where `CI` is set they run Chrome without its sandbox, which many runners do not allow; a live run always keeps it.
