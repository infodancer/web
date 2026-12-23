# Security policy

## Reporting a vulnerability

Report a vulnerability through GitHub's [private vulnerability
reporting](https://github.com/infodancer/web/security/advisories/new), and
name the module (`account`) in the report. Please do not open a public issue
for one. If you cannot use GitHub, email matthewjayhunter@gmail.com with
the subject line `[account security] <short description>`. Use PGP if you'd
like -- keys on keys.openpgp.org under that address. Public issues are
fine for bugs with no security impact.

> account lives in the [infodancer/web](https://github.com/infodancer/web)
> monorepo, so the report form is the monorepo's.

I'll acknowledge within a few days and aim to ship a fix within two
weeks for confirmed issues. This is a personal project maintained on
nights and weekends; please don't expect commercial-grade response
times, but I will take credible reports seriously.

## In scope

- **A deletion that is not all or nothing:** any way for `deletion.Run` to
  return an error with some of its steps committed, or to return success with
  one of them undone or skipped.
- **`deletion.Preview` changing data.**
- **Reaching the wrong person:** an input that makes `UserID.Validate` accept
  an empty id, or `ValidateLegacy` accept a list in which one login names two
  users.

## Out of scope

- Who may delete an account. This package has no notion of the caller; the
  host authorizes the request before it calls `Run`.
- What each step removes. That is the `Deleter` a component or the host
  supplies.
- Copies outside the database: backups, logs, search indexes and mail already
  sent.
