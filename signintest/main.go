package signintest

import (
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	envMailbox   = "SIGNIN_TEST_MAILBOX"
	envPass      = "SIGNIN_TEST_CHALLENGE_PASS" //nolint:gosec // the variable's name, not its value
	envMailToken = "POSTMARK_SERVER_TOKEN"      //nolint:gosec // the variable's name, not its value

	cleanupTimeout = time.Minute
	defaultMinFill = 3500 * time.Millisecond
)

var challengePass = regexp.MustCompile(`^[0-9a-f]{64}$`)

// backend is what a run needs from the hosting side. [Host] is the real one.
type backend interface {
	mailToken(ctx context.Context) (string, error)
	remove(ctx context.Context, tenant, email string, containers []string) (string, error)
	leftovers(ctx context.Context, tenant string) ([]string, error)
}

// Main runs the test for a site with the process's arguments and exits: 0 if
// every step passed and the account was removed, 1 if not, 2 if the run could
// not start.
func Main(site Site) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	c := command{site: site, backend: site.Host, out: os.Stdout, minFill: defaultMinFill}
	code := c.main(ctx, os.Args[1:])
	stop()
	os.Exit(code)
}

type command struct {
	site    Site
	backend backend
	out     io.Writer
	minFill time.Duration
	// mail overrides how the verification email is found.
	mail func(token string) mailbox
}

type mailbox interface {
	waitForLink(ctx context.Context, to string) (message, error)
}

// postmarkBox is a mailbox that looks for one provider's link.
type postmarkBox struct {
	*postmark
	link *regexp.Regexp
}

func (b postmarkBox) waitForLink(ctx context.Context, to string) (message, error) {
	return b.postmark.waitForLink(ctx, to, b.link)
}

type options struct {
	target, out                string
	verify                     verifyMode
	headed, keepAccount, sweep bool
}

func (c command) parse(args []string) (options, error) {
	var o options
	fs := flag.NewFlagSet("signin-test", flag.ContinueOnError)
	fs.SetOutput(c.out)
	fs.StringVar(&o.target, "target", c.site.DefaultTarget, "deployment to test: "+join(sortedKeys(c.site.Targets)))
	verify := fs.String("verify", string(sameBrowser), "where the emailed link is opened: same-browser or other-device")
	fs.BoolVar(&o.headed, "headed", false, "show the browser")
	fs.BoolVar(&o.keepAccount, "keep", false, "leave the account in place; remove it later with --sweep")
	fs.BoolVar(&o.sweep, "sweep", false, "only delete accounts left by runs that died")
	fs.StringVar(&o.out, "out", "", "keep screenshots in this directory")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	o.verify = verifyMode(*verify)
	if o.verify != sameBrowser && o.verify != otherDevice {
		return o, fmt.Errorf("--verify is %s or %s", sameBrowser, otherDevice)
	}
	if _, ok := c.site.Targets[o.target]; !ok {
		return o, fmt.Errorf("no target %q (have: %s)", o.target, join(sortedKeys(c.site.Targets)))
	}
	return o, nil
}

func (c command) print(format string, a ...any) { _, _ = fmt.Fprintf(c.out, format, a...) }

func (c command) main(ctx context.Context, args []string) int {
	if err := c.site.validate(); err != nil {
		c.print("site profile: %v\n", err)
		return 2
	}
	o, err := c.parse(args)
	switch {
	case errors.Is(err, flag.ErrHelp):
		return 0
	case err != nil:
		c.print("%v\n", err)
		return 2
	case o.sweep:
		err = c.sweep(ctx)
	default:
		return c.test(ctx, o)
	}
	if err != nil {
		c.print("%v\n", err)
		return 1
	}
	return 0
}

func (c command) sweep(ctx context.Context) error {
	left, err := c.ownLeftovers(ctx)
	if err != nil {
		return err
	}
	if len(left) == 0 {
		c.print("no leftover test users\n")
	}
	for _, email := range left {
		done, err := c.backend.remove(ctx, c.site.Provider.Tenant, email, c.site.containers())
		if err != nil {
			return fmt.Errorf("%s: %w", email, err)
		}
		c.print("%s\n%s\n", email, indent(done))
	}
	return nil
}

func (c command) ownLeftovers(ctx context.Context) ([]string, error) {
	left, err := c.backend.leftovers(ctx, c.site.Provider.Tenant)
	if err != nil {
		return nil, fmt.Errorf("list leftover test users: %w", err)
	}
	return left, nil
}

// prepare gathers what the run needs before anything is created, and takes
// the secrets out of the environment so that Chrome does not inherit them.
func (c command) prepare(ctx context.Context, o options) (*scenario, error) {
	pass, token := os.Getenv(envPass), os.Getenv(envMailToken)
	for _, k := range []string{envPass, envMailToken} {
		if err := os.Unsetenv(k); err != nil {
			return nil, err
		}
	}
	if pass != "" && !challengePass.MatchString(pass) {
		return nil, errors.New(envPass + " must be 64 hex characters")
	}
	email, err := newAddress(os.Getenv(envMailbox), c.site.Name, time.Now())
	if err != nil {
		return nil, err
	}
	if token == "" {
		if token, err = c.backend.mailToken(ctx); err != nil {
			return nil, err
		}
	}
	s := &scenario{
		site: c.site, target: c.site.Targets[o.target], mode: o.verify, pass: pass, minFill: c.minFill,
		account: account{name: "Signin Test", email: email, password: rand.Text()},
	}
	if c.mail != nil {
		s.mail = c.mail(token)
	} else {
		s.mail = postmarkBox{newPostmark(token), c.site.Provider.verifyLink()}
	}
	return s, nil
}

func (c command) test(ctx context.Context, o options) int {
	s, err := c.prepare(ctx, o)
	if err != nil {
		c.print("%v\n", err)
		return 2
	}
	dir, err := screenshotDir(o.out, c.site.Name)
	if err != nil {
		c.print("%v\n", err)
		return 2
	}
	c.print("%s %s (%s), verify: %s\naccount: %s\n\n", c.site.Name, o.target, s.target.URL, o.verify, s.account.email)

	s.report = &report{out: c.out, dir: dir}
	s.browser, err = launch(ctx, o.headed)
	if err != nil {
		c.print("%v\n", err)
		return 2
	}
	runErr := s.run(ctx)
	s.browser.close()
	if runErr != nil && s.report.failed == "" {
		c.print("%v\n", runErr)
	}

	cleaned := c.cleanup(ctx, o, s.account.email)

	verdict := "passed"
	if runErr != nil {
		verdict = "FAILED"
	}
	c.print("\n%s: %d/%d steps, consent page shown %d time(s)\n", verdict, s.report.passed, s.report.total, s.consents)
	if s.report.failed != "" {
		c.print("stopped at: %s\n", s.report.failed)
	}
	if runErr == nil && o.out == "" {
		if err := os.RemoveAll(dir); err != nil {
			c.print("could not remove the screenshots: %v\n", err)
		}
	} else {
		c.print("screenshots: %s\n", dir)
	}
	if runErr != nil || !cleaned {
		return 1
	}
	return 0
}

// cleanup deletes the account even if the run was interrupted, and looks
// again to be sure: a leftover account is the one thing a run must not leave.
func (c command) cleanup(ctx context.Context, o options, email string) bool {
	c.print("\ncleanup:\n")
	if o.keepAccount {
		c.print("  skipped (--keep); remove the account later with --sweep\n")
		return true
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanupTimeout)
	defer cancel()
	done, err := c.backend.remove(ctx, c.site.Provider.Tenant, email, c.site.containers())
	if err == nil {
		c.print("%s\n", indent(done))
		var left []string
		if left, err = c.ownLeftovers(ctx); err == nil && slices.Contains(left, email) {
			err = errors.New("the user is still there")
		}
	}
	if err != nil {
		c.print("  FAILED: %v\n  try again with --sweep\n", err)
		return false
	}
	return true
}

// screenshotDir makes the directory screenshots go in, readable only by its
// owner: they show the account's pages.
func screenshotDir(out, site string) (string, error) {
	if out == "" {
		return os.MkdirTemp("", "signin-test-"+site+"-")
	}
	dir, err := filepath.Abs(out)
	if err != nil {
		return "", err
	}
	return dir, os.MkdirAll(dir, 0o700)
}

func indent(s string) string { return "  " + strings.ReplaceAll(s, "\n", "\n  ") }
