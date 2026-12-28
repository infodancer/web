package signintest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
)

const (
	settleTimeout = 30 * time.Second
	pollInterval  = 200 * time.Millisecond
)

// actionTimeout bounds one action or one expectation. A test shortens it.
var actionTimeout = 20 * time.Second

// launchOptions are added to every launch. Only this package's tests set them.
var launchOptions []chromedp.ExecAllocatorOption

// browser is one Chrome process. Each page it opens has a private profile, so
// two pages are two people as far as cookies go.
type browser struct {
	ctx   context.Context
	close context.CancelFunc
}

func launch(ctx context.Context, headed bool) (*browser, error) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.WindowSize(1280, 1000), chromedp.Flag("lang", "en-US"))
	if headed {
		opts = append(opts, chromedp.VisibleWindow)
	}
	opts = append(opts, launchOptions...)
	allocCtx, stopAlloc := chromedp.NewExecAllocator(ctx, opts...)
	bctx, stopBrowser := chromedp.NewContext(allocCtx)
	b := &browser{ctx: bctx, close: func() { stopBrowser(); stopAlloc() }}
	if err := chromedp.Do(bctx); err != nil {
		b.close()
		return nil, fmt.Errorf("start Chrome: %w", err)
	}
	return b, nil
}

// page is a tab in a profile of its own.
type page struct {
	ctx   context.Context
	close context.CancelFunc

	mu         sync.Mutex
	challenged string // path of the first page an edge challenge replaced
}

func (b *browser) newPage() (*page, error) {
	p := &page{}
	p.ctx, p.close = chromedp.NewContext(b.ctx,
		chromedp.WithNewBrowserContext(), chromedp.WithListener(p.watch))
	// The first call ties the tab's life to its context, so it must not get
	// one with a timeout.
	if _, err := chromedp.Call(p.ctx, network.Enable, network.EnableParams{}); err != nil {
		p.close()
		return nil, fmt.Errorf("open a page: %w", err)
	}
	return p, nil
}

// watch notes a challenge answered in place of a page. It runs on the
// connection's own goroutine, so it only records.
func (p *page) watch(ev any) {
	e, ok := ev.(*network.EventResponseReceived)
	if !ok || e.Type != network.ResourceTypeDocument || e.Response == nil {
		return
	}
	for k, v := range e.Response.Headers {
		if !strings.EqualFold(k, "cf-mitigated") || fmt.Sprint(v) != "challenge" {
			continue
		}
		p.mu.Lock()
		if u, err := url.Parse(e.Response.URL); err == nil && p.challenged == "" {
			p.challenged = u.Path
		}
		p.mu.Unlock()
	}
}

func (p *page) challengedPath() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.challenged
}

// do runs actions with the usual time limit.
func (p *page) do(actions ...chromedp.Action[chromedp.Void]) error {
	ctx, cancel := context.WithTimeout(p.ctx, actionTimeout)
	defer cancel()
	return chromedp.Do(ctx, actions...)
}

// get runs one action that answers something, with the usual time limit.
func get[T any](p *page, action chromedp.Action[T]) (T, error) {
	ctx, cancel := context.WithTimeout(p.ctx, actionTimeout)
	defer cancel()
	return chromedp.Run(ctx, action)
}

// setCookie adds a cookie the browser sends to exactly one path of one host.
// Leaving the domain out is what keeps it off the host's subdomains.
func (p *page) setCookie(name, value, rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return err
	}
	yes := true
	ctx, cancel := context.WithTimeout(p.ctx, actionTimeout)
	defer cancel()
	_, err = chromedp.Call(ctx, network.SetCookie, network.SetCookieParams{
		Name: name, Value: value, URL: rawURL, Path: u.Path,
		Secure: &yes, HTTPOnly: &yes, SameSite: network.CookieSameSiteStrict,
	})
	if err != nil {
		return errors.New("the browser refused the challenge cookie") // err could repeat the value
	}
	return nil
}

func (p *page) open(rawURL string) error {
	if err := p.do(chromedp.Navigate(rawURL)); err != nil {
		return fmt.Errorf("open %s: %w", withoutQuery(rawURL), err)
	}
	return nil
}

func (p *page) url() string {
	s, err := get(p, chromedp.Location())
	if err != nil {
		return "" // matches nothing, and callers poll
	}
	return s
}

func (p *page) fill(selector, value string) error {
	if err := p.do(chromedp.SendKeys(chromedp.CSS(selector), value)); err != nil {
		return fmt.Errorf("fill %s: %w", selector, err)
	}
	return nil
}

func (p *page) click(selector string) error {
	if err := p.do(chromedp.Click(chromedp.CSS(selector))); err != nil {
		return fmt.Errorf("click %s: %w", selector, err)
	}
	return nil
}

func (p *page) has(selector string) (bool, error) {
	return eval[bool](p, `document.querySelector(%s) !== null`, selector)
}

// text is what the page shows; hidden elements are left out.
func (p *page) text() (string, error) {
	return eval[string](p, `document.body ? document.body.innerText : ""`)
}

// eval runs JavaScript with args quoted into it as JSON.
func eval[T any](p *page, js string, args ...string) (T, error) {
	quoted := make([]any, len(args))
	for i, a := range args {
		b, err := json.Marshal(a)
		if err != nil {
			var zero T
			return zero, err
		}
		quoted[i] = string(b)
	}
	if len(quoted) > 0 {
		js = fmt.Sprintf(js, quoted...)
	}
	return get(p, chromedp.Evaluate[T](js))
}

// waitFor polls until ok answers true. A page in the middle of a navigation
// cannot be asked anything, so an error is only kept for the report.
func (p *page) waitFor(timeout time.Duration, what string, ok func() (bool, error)) error {
	deadline := time.Now().Add(timeout)
	for {
		done, err := ok()
		var stop *stopError
		if errors.As(err, &stop) {
			return stop.err
		}
		if done && err == nil {
			return nil
		}
		if p.ctx.Err() != nil {
			return p.ctx.Err()
		}
		if time.Now().After(deadline) {
			if err != nil {
				return fmt.Errorf("%s (at %s): %w", what, withoutQuery(p.url()), err)
			}
			return fmt.Errorf("%s (at %s)", what, withoutQuery(p.url()))
		}
		time.Sleep(pollInterval)
	}
}

// stopError ends a waitFor at once: waiting longer cannot help.
type stopError struct{ err error }

func (e *stopError) Error() string { return e.err.Error() }

func (p *page) expectText(want string) error {
	return p.waitFor(actionTimeout, fmt.Sprintf("expected the page to say %q", want), func() (bool, error) {
		s, err := p.text()
		return strings.Contains(s, want), err
	})
}

// expectNoText looks once, so it belongs after something that waited for the
// page to be there.
func (p *page) expectNoText(unwanted string) error {
	s, err := p.text()
	if err != nil {
		return err
	}
	if strings.Contains(s, unwanted) {
		return fmt.Errorf("expected the page not to say %q (at %s)", unwanted, withoutQuery(p.url()))
	}
	return nil
}

// navHas looks for a label in the navigation, shown or not: a site may keep
// "Sign out" in a closed menu.
func (p *page) navHas(label string) (bool, error) {
	return eval[bool](p, `[...document.querySelectorAll("nav *, header *")].some(e => e.textContent.trim() === %s)`, label)
}

func (p *page) expectNav(label string) error {
	return p.waitFor(actionTimeout, fmt.Sprintf("expected %q in the navigation", label), func() (bool, error) {
		return p.navHas(label)
	})
}

func (p *page) expectNoNav(label string) error {
	ok, err := p.navHas(label)
	if err != nil {
		return err
	}
	if ok {
		return fmt.Errorf("expected no %q in the navigation (at %s)", label, withoutQuery(p.url()))
	}
	return nil
}

// control finds a visible link or button whose text starts with label, marks
// it, and returns a selector for it and the address it leads to, if any.
func (p *page) control(label string) (selector, href string, err error) {
	type match struct {
		OK   bool   `json:"ok"`
		Href string `json:"href"`
	}
	var found match
	err = p.waitFor(actionTimeout, fmt.Sprintf("expected a link or button %q", label), func() (bool, error) {
		var err error
		found, err = eval[match](p, `(() => {
			const e = [...document.querySelectorAll("a, button")]
				.find(e => e.textContent.trim().startsWith(%s) && e.getClientRects().length > 0);
			document.querySelectorAll("[data-signintest]").forEach(o => o.removeAttribute("data-signintest"));
			if (!e) return {ok: false, href: ""};
			e.setAttribute("data-signintest", "");
			return {ok: true, href: e.href || ""};
		})()`, label)
		return found.OK, err
	})
	return `[data-signintest]`, found.Href, err
}

func (p *page) press(label string) error {
	selector, _, err := p.control(label)
	if err != nil {
		return err
	}
	return p.click(selector)
}

// screenshot tries again for a while: a page that has only just arrived has no
// size yet, and Chrome refuses to photograph it.
func (p *page) screenshot() ([]byte, error) {
	var png []byte
	err := p.waitFor(5*time.Second, "take a screenshot", func() (bool, error) {
		var err error
		png, err = get(p, chromedp.FullScreenshot(100)) // 100 selects PNG
		return err == nil, err
	})
	return png, err
}

// withoutQuery drops what a log should not hold: sign-in state and the
// verification token travel in the query.
func withoutQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "an unreadable address"
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return u.String()
}
