# paging

Offset-based pagination primitives shared across the `infodancer/web`
components and the sites that host them. This is the **data-layer** half of
pagination; the **presentation** half is `infodancer/ui`'s `Pager` /
`ui/pager` partial. Together:

```
paging.Paginate ──► paging.Page ──► ui.NewPager ──► {{template "ui/pager"}}
   (is there a            (one page          (prev/next URLs)     (the nav)
    next page?)            of rows)
```

## Why it exists

Every list page needs the same three things: clamp the requested offset,
fetch one page, and know whether a *next* page exists -- without paying for a
`COUNT(*)`. Each component was re-deriving that (or, worse, silently
truncating at a hard `LIMIT`). This package owns the over-fetch math once so
the components don't.

## JSON APIs

A list endpoint that answers in JSON uses the same two calls and then encodes
the `Page` itself. That is the whole response format, so every API built on
this package returns the same envelope:

```json
{"items": [...], "offset": 50, "page_size": 25, "has_prev": true, "has_next": true}
```

`items` is `[]`, never `null`, when the page is empty. The same prev/next
signal is available as an RFC 8288 `Link` header for clients that would rather
follow a link than build one:

```go
if link := page.LinkHeader(r.URL); link != "" {
    w.Header().Set("Link", link)
}
// Link: </v1/things?size=25>; rel="prev", </v1/things?offset=50&size=25>; rel="next"
```

The targets keep every other query parameter, so filters and sort carry over.
A `?size=` in the request is rewritten to the size that was applied.

## Sorting

`ParseSort` reads `?sort=<key>&dir=asc|desc`, the parameters the
`infodancer/ui` table header writes, against the keys the host accepts:

```go
sort, err := paging.ParseSort(r, paging.Sort{Key: "created", Desc: true}, "created", "name")
```

On an unknown key or direction it returns the default **and**
`paging.ErrInvalidSort`. A page for readers ignores the error and shows the
default order; an API answers 400, since a list in an order the client did not
ask for is a wrong answer it cannot detect. `sort.Key` is always one of the
host's own strings. Mapping it to `ORDER BY` text is still the host's job, and
should be a lookup, never string-building.

## What it is not

- Not a query builder or an ORM. `Paginate` takes a **fetch closure**; the
  host writes its own typed query (pgx/sqlc, `database/sql`, or an in-memory
  slice). The package imports no database driver.
- Not cursor/keyset paging. Offset/limit is enough at these page sizes;
  keyset is a scale problem to solve when a table reaches it.
- Not numbered "page X of Y". That needs a total count; this deliberately
  avoids the second query. A consumer that wants it can keep its own count.

## Usage

```go
// 1. Parse + clamp the request (or build paging.Params directly for a
//    fixed, non-user-selectable page size).
pp := paging.ParseParams(r, 50, 200) // default 50, max 200

// 2. Fetch one page. Paginate over-fetches by one row to detect HasNext.
page, err := paging.Paginate(pp, func(limit, offset int) ([]*Campaign, error) {
    return store.ListCampaigns(ctx, limit, offset)
})
if err != nil { /* ... */ }

// 3. Hand the result to the presentation pager.
pager := ui.NewPager("/campaign/", r.URL.Query(),
    page.Offset, page.PageSize, len(page.Items), page.HasNext)
```

For a page whose size is fixed (not reader-selectable), skip `ParseParams`
and build `paging.Params{Offset: parsedOffset, PageSize: pageSizeConst}`
yourself, so no `?size=` can change it.

## API

| Symbol | Purpose |
|---|---|
| `Params{Offset, PageSize}` | one page request |
| `Page[T]{Items, Offset, PageSize, HasPrev, HasNext}` | one page of results + the prev/next signal; encodes as the JSON envelope |
| `Paginate[T](Params, fetch) (Page[T], error)` | over-fetch by one, trim, set `HasNext` |
| `ParseParams(r, defaultSize, maxSize) Params` | read+clamp `?offset=`/`?size=` |
| `Page.LinkHeader(u) string` | RFC 8288 `Link` value with `rel="prev"` / `rel="next"` |
| `Sort{Key, Desc}`, `Sort.Dir()` | one sort request |
| `ParseSort(r, def, keys...) (Sort, error)` | read `?sort=`/`?dir=` against accepted keys |

`Paginate` clamps a `PageSize < 1` to 1 and a negative `Offset` to 0, so a
malformed request can never ask the fetch closure for a non-positive limit.

See `SECURITY.md` for the trust boundary (the `fetch` closure and its SQL are
the host's responsibility, not this package's).
