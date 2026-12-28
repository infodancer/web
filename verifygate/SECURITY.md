# Security policy

## Reporting a vulnerability

Report a vulnerability through GitHub's [private vulnerability
reporting](https://github.com/infodancer/web/security/advisories/new), and
name the module (`verifygate`) in the report. Please do not open a public issue
for one. If you cannot use GitHub, email matthewjayhunter@gmail.com with
the subject line `[verifygate security] <short description>`. Use PGP if you'd
like -- keys on keys.openpgp.org under that address. Public issues are
fine for bugs with no security impact.

> verifygate lives in the [infodancer/web](https://github.com/infodancer/web)
> monorepo, so the report form is the monorepo's.

I'll acknowledge within a few days and aim to ship a fix within two
weeks for confirmed issues. This is a personal project maintained on
nights and weekends; please don't expect commercial-grade response
times, but I will take credible reports seriously.

## What this component protects

It stands between an unverified account and whatever a site lets only verified users do, so the property that matters is that it stops them:

- **An unverified user never passes `Stop`.** That holds with no provider configured and when the page fails to render.
- **`Writes` lists the methods that pass**, not the ones it stops, so an unusual method is stopped.
- **Nothing on the page is trusted.** The address, the action and the path to return to are escaped by `html/template`.
- **Links stay where the site put them.** Paths in the configuration must be local, and the provider's URL must be absolute http or https.
- **The page is not cached**, since it names the user's address.

## In scope

- Any request by a signed-in, unverified viewer that gets past `Stop` or `Writes`.
- Script or markup injection through the address, the action or the request URL.

## Out of scope

- **Anonymous requests.** They pass by design; the handler behind the gate must require a sign-in itself.
- **State changes made by a GET handler**, which `Writes` lets through.
- **The `return` parameter.** The site's sign-in has to check that it is a local path, whoever built the link.
- Vulnerabilities in upstream dependencies -- please report those to their respective upstreams.
