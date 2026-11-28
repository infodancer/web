# Security policy

## Reporting a vulnerability

This repository is currently private. If you have access to it and have
found a vulnerability, email matthewjayhunter@gmail.com with the subject
line `[redirect security] <short description>`. Use PGP if you'd like --
keys on keys.openpgp.org under that address.

> redirect lives in the [infodancer/web](https://github.com/infodancer/web)
> monorepo. If that repository later becomes public, this section will be
> updated to lead with GitHub's [private vulnerability reporting][gh-pvr]
> with email as a fallback.

[gh-pvr]: https://docs.github.com/en/code-security/security-advisories/guidance-on-reporting-and-writing-information-about-vulnerabilities/privately-reporting-a-security-vulnerability

I'll acknowledge within a few days and aim to ship a fix within two
weeks for confirmed issues. This is a personal project maintained on
nights and weekends; please don't expect commercial-grade response
times, but I will take credible reports seriously.

## What this component protects

A redirect is followed by a visitor's browser, so the property that
matters is where it can send them:

- **Never off the site.** Both paths are validated before they are
  stored: absolute, RFC 3986 path characters only, well-formed percent
  escapes, no empty, `.` or `..` segment. A leading `//` or `\`, a scheme,
  a host, a query, a fragment, whitespace, controls and non-ASCII are all
  refused. The target a host writes into its `Location` header is always
  a path on its own site.
- **Nothing from the request is reflected.** The target comes only from
  the table; no part of the incoming URL is copied onto it.
- **One hop, no loops.** Chains are collapsed on write and a path cannot
  redirect to itself, so a lookup never sends a browser around a cycle.

## In scope

- Any input that `Add` accepts and that a browser would resolve to
  another origin when used as a `Location` header.
- Any way to make `Lookup` return a target that `Add` would have refused.
- Redirect loops or chains reachable through the public API.
- SQL injection in the generated query layer.

## Out of scope

- **Disclosure of paths.** A redirect reveals that its old path existed
  and what the new one is. That is the design: URLs are not secrets and
  the target page runs its own access checks.
- **Who may add a redirect.** The component has no notion of users. A
  host that lets an untrusted party choose the paths it passes to `Add`
  owns that decision.
- Issues that require the attacker to already have database or
  filesystem access on the host.
- Vulnerabilities in upstream dependencies (`pgx`, `goose`, `sqlc`) --
  please report those to their respective upstreams. I track advisories
  and will bump dependencies.
