package signintest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"time"
)

// postmark reads the verification email back from the service that sent it.
// Postmark keeps every message it accepts, so no mailbox access is needed.
type postmark struct {
	base  string // API origin
	token string
	poll  time.Duration
}

type message struct {
	link, subject, from string
}

func newPostmark(token string) *postmark {
	return &postmark{base: "https://api.postmarkapp.com", token: token, poll: 3 * time.Second}
}

func (p *postmark) get(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Postmark-Server-Token", p.token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("mail service answered HTTP %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// waitForLink polls until a message to the address carries a link matching re.
// A message is listed a moment before its body can be read, and asking in that
// gap is an error, so an error on one message means "not yet": it is kept for
// the timeout report and the poll goes round again.
func (p *postmark) waitForLink(ctx context.Context, to string, re *regexp.Regexp) (message, error) {
	var last error
	seen := 0
	for {
		var list struct {
			Messages []struct{ MessageID string }
		}
		if err := p.get(ctx, "/messages/outbound?count=5&offset=0&recipient="+url.QueryEscape(to), &list); err != nil {
			if ctx.Err() == nil {
				return message{}, fmt.Errorf("list messages: %w", err)
			}
		} else {
			seen = len(list.Messages)
		}
		for _, m := range list.Messages {
			var d struct{ TextBody, HtmlBody, Subject, From string } //nolint:revive // Postmark's own field names
			if err := p.get(ctx, "/messages/outbound/"+url.PathEscape(m.MessageID)+"/details", &d); err != nil {
				last = err
				continue
			}
			if hit := re.FindString(d.TextBody + "\n" + d.HtmlBody); hit != "" {
				return message{link: hit, subject: d.Subject, from: d.From}, nil
			}
		}
		select {
		case <-ctx.Done():
			err := fmt.Errorf("no message with a verification link reached %s in time (%d seen)", to, seen)
			return message{}, errors.Join(err, last)
		case <-time.After(p.poll):
		}
	}
}
