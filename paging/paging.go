// Package paging provides offset-based pagination primitives shared across the
// infodancer/web components and the sites that host them. It is the data-layer
// companion to the presentation-layer infodancer/ui Pager: [Paginate] decides
// "is there a next page" without a COUNT(*), and its [Page] result feeds
// ui.NewPager to render the prev/next nav.
//
// The helper is storage-agnostic. Paginate takes a fetch closure rather than a
// query handle, so it works with any source that can honor a limit and offset
// -- a pgx/sqlc query, database/sql, or an in-memory slice -- and the package
// pulls in no database driver. The host writes its own typed list query; this
// package owns only the over-fetch math and the request-parsing clamp.
package paging

import (
	"errors"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

// Params is one page request: a zero-based Offset into a result set and the
// PageSize (rows per page). Build it from a fixed per-page constant plus the
// request's ?offset=, or with [ParseParams].
type Params struct {
	Offset   int
	PageSize int
}

// Page is one page of results plus the prev/next signal a pager needs. HasNext
// is detected without a COUNT(*): [Paginate] over-fetches one row and reports
// whether it came back. HasPrev is simply Offset > 0.
//
// A Page is also the JSON body of a paged list endpoint: encode it as it is and
// every API built on this package answers with the same envelope. Items is
// never nil in a Page that [Paginate] returned, so it encodes as [] when there
// are no rows.
type Page[T any] struct {
	Items    []T  `json:"items"`
	Offset   int  `json:"offset"`
	PageSize int  `json:"page_size"`
	HasPrev  bool `json:"has_prev"`
	HasNext  bool `json:"has_next"`
}

// LinkHeader returns the value of an RFC 8288 Link header pointing at the
// neighbouring pages: rel="prev" when there is one, rel="next" when there is
// one, and "" when the page has neither, in which case no header should be set.
// It says in a header what HasPrev and HasNext say in the body, for clients
// that would rather follow a link than build one.
//
//	if link := page.LinkHeader(r.URL); link != "" {
//	    w.Header().Set("Link", link)
//	}
//
// u is the URL of the request that produced the page. Each target is u with
// its ?offset= replaced and every other parameter kept, so filters and sort
// carry over; the offset is left out at zero. A ?size= already in u is
// rewritten to the size that was applied, which may be smaller than the one
// asked for; a URL without one is not given one, so a fixed-size page keeps
// clean links. A server's r.URL is usually just a path and query, which makes
// the targets relative references. RFC 8288 allows that, and the client
// resolves them against the URL it requested.
//
// The query is re-encoded, so nothing in it can close the angle brackets or
// start a new header line.
func (p Page[T]) LinkHeader(u *url.URL) string {
	var links []string
	if p.HasPrev {
		links = append(links, p.link(u, max(p.Offset-p.PageSize, 0), "prev"))
	}
	// An offset the next page cannot be added to has no next link. Wrapping
	// would write a link back to the first page, and a client following
	// rel="next" until it runs out would never stop.
	if p.HasNext && p.Offset <= math.MaxInt-p.PageSize {
		links = append(links, p.link(u, p.Offset+p.PageSize, "next"))
	}
	return strings.Join(links, ", ")
}

func (p Page[T]) link(u *url.URL, offset int, rel string) string {
	target := *u
	q := target.Query()
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	} else {
		q.Del("offset")
	}
	if q.Has("size") {
		q.Set("size", strconv.Itoa(p.PageSize))
	}
	target.RawQuery = q.Encode()
	target.Fragment = ""
	return "<" + target.String() + `>; rel="` + rel + `"`
}

// Paginate runs fetch once with limit = PageSize+1, trims the sentinel row, and
// sets HasNext from whether it was present -- so prev/next paging costs a single
// query, not a page query plus a COUNT(*). The caller's own typed list query is
// the fetcher; Paginate owns only the over-fetch math.
//
//	page, err := paging.Paginate(pp, func(limit, offset int) ([]*Creature, error) {
//	    p := listParams; p.Limit, p.Offset = limit, offset
//	    return store.ListCreatures(ctx, p)
//	})
//	pager := ui.NewPager("/bestiary/", q, page.Offset, page.PageSize, len(page.Items), page.HasNext)
//
// A PageSize < 1 is treated as 1 and a negative Offset as 0, so a malformed
// request can't ask for a zero-or-negative limit. Numbered "page X of Y" UI,
// which does need a total count, is a separate opt-in concern and not built here.
func Paginate[T any](p Params, fetch func(limit, offset int) ([]T, error)) (Page[T], error) {
	size := p.PageSize
	if size < 1 {
		size = 1
	}
	offset := p.Offset
	if offset < 0 {
		offset = 0
	}
	items, err := fetch(size+1, offset)
	if err != nil {
		return Page[T]{}, err
	}
	page := Page[T]{Offset: offset, PageSize: size, HasPrev: offset > 0}
	if len(items) > size {
		page.HasNext = true
		items = items[:size]
	}
	if items == nil {
		items = []T{}
	}
	page.Items = items
	return page, nil
}

// ParseParams reads ?offset= and ?size= from the request and clamps them into a
// safe [Params]: Offset is non-negative; PageSize defaults to defaultSize, and a
// user-supplied ?size= is honored but bounded to [1, maxSize] (maxSize <= 0
// means no upper bound). It is the one place a handler parses paging input, for
// pages that let the reader choose a page size.
//
// A page whose size is fixed (not user-selectable) should skip this helper and
// build [Params] directly from its own constant plus the parsed ?offset= -- that
// way no ?size= can change it at all.
func ParseParams(r *http.Request, defaultSize, maxSize int) Params {
	q := r.URL.Query()

	offset := 0
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n > 0 {
		offset = n
	}

	size := defaultSize
	if n, err := strconv.Atoi(q.Get("size")); err == nil && n > 0 {
		size = n
	}
	if size < 1 {
		size = 1
	}
	if maxSize > 0 && size > maxSize {
		size = maxSize
	}

	return Params{Offset: offset, PageSize: size}
}

// Sort is one sort request: the key to order by and the direction. Key is one
// of the names the host accepts, never a column or an expression; turning it
// into ORDER BY text is the host's job, by looking it up, not by writing it
// into a query.
type Sort struct {
	Key  string
	Desc bool
}

// Dir returns the direction as it is written in the query: "asc" or "desc".
func (s Sort) Dir() string {
	if s.Desc {
		return "desc"
	}
	return "asc"
}

// ErrInvalidSort is returned by [ParseSort] for a ?sort= that is not one of the
// accepted keys or a ?dir= that is neither "asc" nor "desc".
var ErrInvalidSort = errors.New("paging: invalid sort")

// ParseSort reads ?sort= and ?dir= from the request. keys are the sort keys the
// host accepts, matched exactly; def is the order a request gets when it asks
// for none.
//
// ?sort=<key> alone sorts ascending, ?sort=<key>&dir=desc descending, and
// ?dir= alone applies to def's key. These are the parameters the infodancer/ui
// table header writes.
//
// On a key that is not accepted or a direction that is not "asc" or "desc" it
// returns def together with [ErrInvalidSort]. That one return serves both kinds
// of host. A page for readers ignores the error and shows the default order,
// the way [ParseParams] clamps a bad offset instead of failing the page. An API
// answers 400, because a list in an order the client did not ask for, sent as
// though it were, is a wrong answer the client cannot detect.
//
// The Sort it returns holds a key from keys or def.Key and nothing else, so no
// text from the request reaches the host's query through it.
func ParseSort(r *http.Request, def Sort, keys ...string) (Sort, error) {
	q := r.URL.Query()
	if !q.Has("sort") && !q.Has("dir") {
		return def, nil
	}

	s := Sort{Key: def.Key}
	if q.Has("sort") {
		key := q.Get("sort")
		i := slices.Index(keys, key)
		if i < 0 {
			return def, ErrInvalidSort
		}
		// Take the host's copy of the key rather than the request's.
		s.Key = keys[i]
	}
	switch q.Get("dir") {
	case "", "asc":
	case "desc":
		s.Desc = true
	default:
		return def, ErrInvalidSort
	}
	return s, nil
}
