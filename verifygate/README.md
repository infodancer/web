# verifygate

Keeps a signed-in user whose email address is not verified from doing what needs a verified one, and tells them how to fix it. It is for a site that signs its users in through webauth.

```go
gate, err := verifygate.New(verifygate.Config{
	Viewer:      currentViewer, // func(*http.Request) (verifygate.Viewer, bool)
	Chrome:      chrome,        // func(*http.Request) ui.DocumentData
	IssuerURL:   "https://id.example.com/t/acme",
	SignInPath:  "/login",
	AccountPath: "/profile/edit",
	NoticeClass: "alert",
})

// In a handler, after it has sent anonymous visitors to sign in:
if gate.Stop(w, r, "write a review") {
	return
}

// Around a mounted component: reading stays open, writing does not.
mux.Handle("/faq/", gate.Writes("post here", http.StripPrefix("/faq", faq.Routes())))

// On the account page:
gate.Notice(r)
```

## Behavior

- **`Stop`** answers an unverified user with a "Verify your email first" page in the site's own chrome. The page names the address the link went to, links to the provider's resend page, and offers to refresh the account. For an htmx request it replaces the page body, whatever element made the request.
- **`Writes`** applies `Stop` to every method except GET, HEAD and OPTIONS.
- **`Notice`** is the same help in a few lines, or nothing for a user with nothing to verify.
- **Refreshing** goes through the site's own sign-in again, which is how the site learns that an address has been verified. The user comes back to the page they were stopped on, or to the account page after a blocked POST.
- **Anonymous visitors pass.** The gate has no opinion on who must sign in; the handler behind it does.
- **Without `IssuerURL`** the gate still stops an unverified user, but shows no resend or refresh link.

It has no database and serves no routes.

## Resending is a link

A form on the site that posts to the provider looks simpler and does not work well. When the two are hosts of one domain, the browser sends the provider its session cookie with the post, and the provider refuses a form it did not issue. A link to the provider's own page avoids that, and needs no exception in the site's `form-action` policy.
