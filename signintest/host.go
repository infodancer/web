package signintest

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Host is the machine the provider and the site run on, reached over ssh as a
// user with passwordless sudo. The provider's admin token is used there and
// never brought back.
type Host struct {
	SSH string // user@address
	// MailEnvFile is an env file whose MailTokenVar holds the Postmark server
	// token. POSTMARK_SERVER_TOKEN in the environment overrides it.
	MailEnvFile  string
	MailTokenVar string
	// ProviderConfig is webauth's config file, read for its admin_token.
	ProviderConfig string
	// AdminURL is webauth's admin API as seen from the host.
	AdminURL string
	// DeleteUser is the site's own command, run in each target's container
	// with the address appended. It exits 3 when there is no such user.
	DeleteUser []string
}

//go:embed cleanup.sh
var cleanupScript string

//go:embed leftovers.sh
var leftoversScript string

//nolint:gosec // reads a token on the host; holds none
const mailTokenScript = `set -eu
. "$1"
printf '%s' "${!2}"
`

// remoteArg is what may be passed to the host. ssh joins its arguments into
// one string for a remote shell, so anything a shell reads is refused.
var remoteArg = regexp.MustCompile(`^[A-Za-z0-9@._:/+=-]+$`)

// run feeds a script to bash on the host's stdin with args as its positional
// parameters, so no value is ever pasted into shell text.
func (h Host) run(ctx context.Context, script string, args ...string) (string, error) {
	if strings.HasPrefix(h.SSH, "-") {
		return "", fmt.Errorf("Host.SSH %q is not an address", h.SSH)
	}
	for _, a := range args {
		if !remoteArg.MatchString(a) {
			return "", fmt.Errorf("refusing to pass %q to the host", a)
		}
	}
	argv := append([]string{"-o", "ConnectTimeout=10", "-o", "BatchMode=yes", h.SSH, "sudo", "bash", "-s", "--"}, args...)
	cmd := exec.CommandContext(ctx, "ssh", argv...) //nolint:gosec // every argument is checked above
	cmd.Stdin = strings.NewReader(script)
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("on the host: %w: %s", err, lastLine(errOut.String()+out.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func (h Host) mailToken(ctx context.Context) (string, error) {
	token, err := h.run(ctx, mailTokenScript, h.MailEnvFile, h.MailTokenVar)
	if err == nil && token == "" {
		err = errors.New("empty")
	}
	if err != nil {
		return "", fmt.Errorf("read the mail service token: %w", err)
	}
	return token, nil
}

// remove deletes the throwaway user from the provider and from every
// container, and reports what it did. Running it again is harmless.
func (h Host) remove(ctx context.Context, tenant, email string, containers []string) (string, error) {
	if !isThrowaway(email) {
		return "", fmt.Errorf("refusing to delete an address this tool did not create: %s", email)
	}
	args := slices.Concat(
		[]string{email, tenant, h.ProviderConfig, h.AdminURL, strconv.Itoa(len(h.DeleteUser))},
		h.DeleteUser, containers)
	return h.run(ctx, withPattern(cleanupScript), args...)
}

// leftovers lists throwaway users of this site still at the provider.
func (h Host) leftovers(ctx context.Context, tenant string) ([]string, error) {
	out, err := h.run(ctx, withPattern(leftoversScript), tenant, h.ProviderConfig, h.AdminURL)
	return strings.Fields(out), err
}

// withPattern puts the address pattern, a constant, into a script.
func withPattern(script string) string {
	return strings.ReplaceAll(script, "@ADDRESS@", addressPattern)
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	return s[strings.LastIndex(s, "\n")+1:]
}
