// Package verifygate keeps a signed-in user whose email address is not
// verified from doing what needs a verified one, and tells them how to fix it.
//
// It is for a site that signs its users in through webauth: the provider sends
// the verification mail and records the result, and the site learns of it from
// the claims of a sign-in.
//
// The gate decides nothing about anonymous visitors: they pass, and the handler
// behind it must send them to sign in, as it would without the gate.
package verifygate

import (
	"errors"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/infodancer/ui"
)

// Viewer is what the gate needs to know about the signed-in user.
type Viewer struct {
	// Email is shown to the user, who may have mistyped it when signing up.
	Email string
	// Verified is the provider's word that the address is theirs.
	Verified bool
}

// Config configures a [Gate].
type Config struct {
	// Viewer returns the signed-in user, or false for an anonymous request.
	// Required.
	Viewer func(*http.Request) (Viewer, bool)

	// Chrome supplies the site's page around the gate's text. Required.
	Chrome func(*http.Request) ui.DocumentData

	// IssuerURL is the provider's base URL for this site's tenant, such as
	// "https://id.example.com/t/acme". Empty means the site has no provider:
	// the gate still stops an unverified user, but offers no way to resend.
	IssuerURL string

	// SignInPath is the site's own sign-in start, which accepts a "return"
	// parameter naming the local path to come back to, and must check that it
	// is local. Going through it again is how the site learns that an address
	// has been verified. Required.
	SignInPath string

	// AccountPath is the page about the user's own account. Required.
	AccountPath string

	// NoticeClass is the class attribute of the element [Gate.Notice] returns.
	NoticeClass string

	// Logger defaults to [slog.Default].
	Logger *slog.Logger
}

// Gate stops unverified users. Its methods are safe for concurrent use.
type Gate struct {
	cfg    Config
	resend string // "" without a provider
}

// New checks cfg and returns a Gate.
func New(cfg Config) (*Gate, error) {
	if cfg.Viewer == nil || cfg.Chrome == nil {
		return nil, errors.New("verifygate: Viewer and Chrome are required")
	}
	for name, p := range map[string]string{"SignInPath": cfg.SignInPath, "AccountPath": cfg.AccountPath} {
		if !localPath(p) {
			return nil, fmt.Errorf("verifygate: %s must be a path on this site, not %q", name, p)
		}
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}
	g := &Gate{cfg: cfg}
	if cfg.IssuerURL != "" {
		u, err := url.Parse(cfg.IssuerURL)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.RawQuery != "" || u.Fragment != "" {
			return nil, errors.New("verifygate: IssuerURL must be an absolute http or https URL without a query")
		}
		g.resend = u.JoinPath("resend-verification").String()
	}
	return g, nil
}

// localPath reports whether p is a plain path a browser keeps on this site.
func localPath(p string) bool {
	return strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && !strings.ContainsAny(p, "\\?#")
}

// Stop answers r with the "verify your email first" page and returns true if
// the viewer is signed in with an unverified address. Otherwise it writes
// nothing and returns false. action completes "To ..., please verify", such as
// "write a review".
//
// The page is a 200, so that htmx shows it.
func (g *Gate) Stop(w http.ResponseWriter, r *http.Request, action string) bool {
	v, ok := g.cfg.Viewer(r)
	if !ok || v.Verified {
		return false
	}
	h := w.Header()
	h.Set("Cache-Control", "private, no-store") // it names the user's address
	if r.Header.Get("HX-Request") == "true" {
		h.Set("HX-Retarget", "body")
		h.Set("HX-Reswap", "innerHTML")
	}
	returnTo := g.cfg.AccountPath
	if r.Method == http.MethodGet {
		returnTo = r.URL.RequestURI()
	}
	d := g.data(v, returnTo)
	d.Action = action
	body, err := render("gate", d)
	if err == nil {
		err = ui.RenderDocument(w, ui.DocumentPage{
			DocumentData: g.cfg.Chrome(r),
			Title:        "Verify your email first",
			Body:         body,
		})
	}
	if err != nil {
		g.cfg.Logger.Error("verifygate: render page", "action", action, "err", err)
	}
	return true
}

// Writes wraps next so that an unverified user can read through it but not
// change anything: every method other than GET, HEAD and OPTIONS goes through
// [Gate.Stop]. Mount it outside [http.StripPrefix], so that it sees the path
// the browser asked for.
func (g *Gate) Writes(action string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if g.Stop(w, r, action) {
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Notice returns a short reminder to put on the user's account page, or "" if
// the viewer has nothing to verify or the site has no provider.
func (g *Gate) Notice(r *http.Request) template.HTML {
	v, ok := g.cfg.Viewer(r)
	if !ok || v.Verified || g.resend == "" {
		return ""
	}
	out, err := render("notice", g.data(v, g.cfg.AccountPath))
	if err != nil {
		g.cfg.Logger.Error("verifygate: render notice", "err", err)
		return ""
	}
	return out
}

type pageData struct {
	Action, Email, Class     string
	Resend, Refresh, Account string
}

func (g *Gate) data(v Viewer, returnTo string) pageData {
	d := pageData{Email: v.Email, Class: g.cfg.NoticeClass, Resend: g.resend, Account: g.cfg.AccountPath}
	if g.resend != "" {
		d.Refresh = g.cfg.SignInPath + "?" + url.Values{"return": {returnTo}}.Encode()
	}
	return d
}

func render(name string, d pageData) (template.HTML, error) {
	var b strings.Builder
	if err := pages.ExecuteTemplate(&b, name, d); err != nil {
		return "", err
	}
	return template.HTML(b.String()), nil //nolint:gosec // html/template escaped it
}

// Resending is a link to the provider's own page, not a form posted to it. The
// site and the provider are often two hosts of one domain, where the browser
// sends the provider its session cookie along with the post, and the provider
// then rightly refuses a form it did not issue. A link also needs no exception
// in the site's form-action policy.
var pages = template.Must(template.New("").Parse(`
{{- define "gate" -}}
<header class="app-page-header"><h1>Verify your email first</h1></header>
<section class="app-section app-prose">
<p>To {{.Action}}, please verify the email address on your account. We emailed a verification link{{with .Email}} to <strong>{{.}}</strong>{{end}} when you signed up.</p>
{{- if .Resend}}
<p>Already clicked the link? <a href="{{.Refresh}}">Refresh your account</a> and try again.</p>
<p><a class="app-btn" href="{{.Resend}}">Resend verification email</a></p>
{{- end}}
<p class="app-page-meta"><a href="{{.Account}}">Account settings</a></p>
</section>
{{- end -}}
{{- define "notice" -}}
<div{{with .Class}} class="{{.}}"{{end}}>
<strong>Verify your email.</strong> Some actions stay locked until you confirm {{with .Email}}<strong>{{.}}</strong>{{else}}your address{{end}}.
<p>Didn't get the link? <a href="{{.Resend}}">Resend verification email</a>. Already clicked the link? <a href="{{.Refresh}}">Refresh your account</a> to unlock them.</p>
</div>
{{- end -}}
`))
