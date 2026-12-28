package signintest

import (
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// Every address a run creates is a mailbox of the operator's plus a tag:
//
//	me+signin-test-<site>-<14 digits>-<random>@example.com
//
// Cleanup refuses an address without that whole tag, here and again on the
// host, so it cannot delete anyone else's account. The mailbox has to be real:
// the provider refuses a domain that takes no mail.
//
// The pattern uses only syntax that Go, grep -E and Python share.
const addressPattern = `[a-z0-9._-]+[+]signin-test-[a-z0-9]+-[0-9]{14}-[a-z0-9]+@[a-z0-9.-]+`

var (
	addressRE = regexp.MustCompile(`^` + addressPattern + `$`)
	mailboxRE = regexp.MustCompile(`^([a-z0-9._-]+)@([a-z0-9.-]+)$`)
)

func isThrowaway(email string) bool { return addressRE.MatchString(email) }

func newAddress(mailbox, site string, now time.Time) (string, error) {
	m := mailboxRE.FindStringSubmatch(mailbox)
	if m == nil {
		return "", errors.New("set SIGNIN_TEST_MAILBOX to a mailbox of yours that accepts plus-addresses, such as me@example.com")
	}
	email := fmt.Sprintf("%s+signin-test-%s-%s-%s@%s",
		m[1], site, now.UTC().Format("20060102150405"), strings.ToLower(rand.Text()[:6]), m[2])
	if !isThrowaway(email) {
		return "", fmt.Errorf("built an address cleanup would refuse: %s", email)
	}
	return email, nil
}
