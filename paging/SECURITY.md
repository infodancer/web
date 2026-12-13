# Security policy

## Reporting a vulnerability

Report a vulnerability through GitHub's [private vulnerability
reporting](https://github.com/infodancer/web/security/advisories/new), and
name the module (`paging`) in the report. Please do not open a public issue
for one. If you cannot use GitHub, email matthewjayhunter@gmail.com with
the subject line `[paging security] <short description>`. Use PGP if you'd
like -- keys on keys.openpgp.org under that address. Public issues are
fine for bugs with no security impact.

> paging lives in the [infodancer/web](https://github.com/infodancer/web)
> monorepo, so the report form is the monorepo's.

I'll acknowledge within a few days and aim to ship a fix within two
weeks for confirmed issues. This is a personal project maintained on
nights and weekends; please don't expect commercial-grade response
times, but I will take credible reports seriously.

## In scope

- **Integer handling in `ParseParams` and `Paginate`:** a crafted
  `?offset=` or `?size=` that escapes the clamps (negative, overflow, or
  a value that reaches the underlying query as an unbounded limit) and
  turns a page request into a full-table scan or out-of-range read.
- **The over-fetch contract:** any input that makes `Paginate` return
  the sentinel row to the caller (a cross-page data leak) or miscompute
  `HasNext`/`HasPrev`.
- **`Page.LinkHeader`:** a request URL that makes the returned value
  carry a line break, a target that escapes its angle brackets, or a link
  the request did not ask for (header injection through the query).
- **`ParseSort`:** any request that makes it return a key other than one
  the host passed in or the default's.

## Out of scope

- The caller's `fetch` closure and the SQL it runs. This package never
  builds a query or touches a database; it passes a clamped `limit` and
  `offset` to code the host owns. SQL injection, row-level authorization,
  and query cost live in that closure, not here.
- Denial of service from a host that ignores the clamped `PageSize` and
  fetches an unbounded result anyway.
