package paging_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/infodancer/web/paging"
	"github.com/stretchr/testify/require"
)

// fetcher returns a fetch closure over an in-memory slice of n sequential ints,
// honoring limit/offset exactly as a SQL LIMIT/OFFSET would. It records the
// limit it was called with so tests can assert the over-fetch.
func fetcher(n int, gotLimit *int) func(limit, offset int) ([]int, error) {
	return func(limit, offset int) ([]int, error) {
		if gotLimit != nil {
			*gotLimit = limit
		}
		var out []int
		for i := offset; i < n && len(out) < limit; i++ {
			out = append(out, i)
		}
		return out, nil
	}
}

func TestPaginate_OverFetchesByOneAndTrims(t *testing.T) {
	var limit int
	// 10 rows, page size 3, first page: over-fetch asks for 4, returns 3 + HasNext.
	page, err := paging.Paginate(paging.Params{Offset: 0, PageSize: 3}, fetcher(10, &limit))
	require.NoError(t, err)
	require.Equal(t, 4, limit, "fetch is called with PageSize+1")
	require.Equal(t, []int{0, 1, 2}, page.Items, "the sentinel row is trimmed off")
	require.False(t, page.HasPrev, "first page has no prev")
	require.True(t, page.HasNext, "the extra row signals a next page")
	require.Equal(t, 0, page.Offset)
	require.Equal(t, 3, page.PageSize)
}

func TestPaginate_LastPageHasNoNext(t *testing.T) {
	// 10 rows, page size 3, offset 9: only row 9 remains, no sentinel.
	page, err := paging.Paginate(paging.Params{Offset: 9, PageSize: 3}, fetcher(10, nil))
	require.NoError(t, err)
	require.Equal(t, []int{9}, page.Items)
	require.True(t, page.HasPrev, "offset>0 means a prev page exists")
	require.False(t, page.HasNext, "no extra row, so no next page")
}

func TestPaginate_ExactFullPageHasNoNext(t *testing.T) {
	// 6 rows, page size 3, offset 3: rows 3,4,5 with nothing after — boundary case
	// where the page is full but there is no further row.
	page, err := paging.Paginate(paging.Params{Offset: 3, PageSize: 3}, fetcher(6, nil))
	require.NoError(t, err)
	require.Equal(t, []int{3, 4, 5}, page.Items)
	require.False(t, page.HasNext, "a full final page still reports no next")
}

func TestPaginate_ClampsBadParams(t *testing.T) {
	var limit int
	page, err := paging.Paginate(paging.Params{Offset: -5, PageSize: 0}, fetcher(10, &limit))
	require.NoError(t, err)
	require.Equal(t, 2, limit, "PageSize<1 clamps to 1, so over-fetch asks for 2")
	require.Equal(t, 0, page.Offset, "negative offset clamps to 0")
	require.Equal(t, 1, page.PageSize)
	require.False(t, page.HasPrev)
}

func TestPaginate_PropagatesFetchError(t *testing.T) {
	want := errors.New("db down")
	page, err := paging.Paginate(paging.Params{PageSize: 5}, func(limit, offset int) ([]int, error) {
		return nil, want
	})
	require.ErrorIs(t, err, want)
	require.Zero(t, page, "a fetch error yields the zero Page")
}

func TestParseParams_OffsetAndSize(t *testing.T) {
	cases := []struct {
		query      string
		wantOffset int
		wantSize   int
	}{
		{"", 0, 50},                   // defaults
		{"offset=100", 100, 50},       // offset honored
		{"offset=-3", 0, 50},          // negative offset clamps to 0
		{"offset=abc", 0, 50},         // garbage offset ignored
		{"size=25", 0, 25},            // user size within bounds
		{"size=999", 0, 200},          // size clamped to maxSize
		{"size=0", 0, 50},             // non-positive size ignored -> default
		{"offset=20&size=10", 20, 10}, // both
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/list?"+tc.query, nil)
			p := paging.ParseParams(r, 50, 200)
			require.Equal(t, tc.wantOffset, p.Offset)
			require.Equal(t, tc.wantSize, p.PageSize)
		})
	}
}

func TestParseParams_NoMaxBound(t *testing.T) {
	r := httptest.NewRequest("GET", "/list?size=5000", nil)
	p := paging.ParseParams(r, 50, 0) // maxSize 0 => unbounded
	require.Equal(t, 5000, p.PageSize)
}

// Example wiring: Paginate over a typed query, ready for ui.NewPager.
func ExamplePaginate() {
	page, _ := paging.Paginate(paging.Params{Offset: 0, PageSize: 2},
		func(limit, offset int) ([]string, error) {
			all := []string{"a", "b", "c"}
			end := offset + limit
			if end > len(all) {
				end = len(all)
			}
			return all[offset:end], nil
		})
	fmt.Println(page.Items, page.HasNext)
	// Output: [a b] true
}

func TestPage_JSONShape(t *testing.T) {
	page, err := paging.Paginate(paging.Params{Offset: 2, PageSize: 2}, fetcher(5, nil))
	require.NoError(t, err)
	b, err := json.Marshal(page)
	require.NoError(t, err)
	require.JSONEq(t, `{"items":[2,3],"offset":2,"page_size":2,"has_prev":true,"has_next":true}`, string(b))
}

// A page with no rows encodes its items as an empty array. A client iterating
// the field should not have to handle null as a third case.
func TestPage_JSONEmptyItemsIsAnArray(t *testing.T) {
	page, err := paging.Paginate(paging.Params{Offset: 40, PageSize: 2}, func(limit, offset int) ([]int, error) {
		return nil, nil
	})
	require.NoError(t, err)
	require.NotNil(t, page.Items)
	b, err := json.Marshal(page)
	require.NoError(t, err)
	require.JSONEq(t, `{"items":[],"offset":40,"page_size":2,"has_prev":true,"has_next":false}`, string(b))
}

func TestPage_LinkHeader(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target string
		params paging.Params
		rows   int
		want   string
	}{
		{"first page of several", "/v1/things?size=2", paging.Params{PageSize: 2}, 5,
			`</v1/things?offset=2&size=2>; rel="next"`},
		{"middle page", "/v1/things?offset=2&size=2", paging.Params{Offset: 2, PageSize: 2}, 5,
			`</v1/things?size=2>; rel="prev", </v1/things?offset=4&size=2>; rel="next"`},
		{"last page", "/v1/things?offset=4&size=2", paging.Params{Offset: 4, PageSize: 2}, 5,
			`</v1/things?offset=2&size=2>; rel="prev"`},
		{"only page", "/v1/things?size=10", paging.Params{PageSize: 10}, 5, ""},
		{"prev never goes below zero", "/v1/things?offset=1&size=2", paging.Params{Offset: 1, PageSize: 2}, 5,
			`</v1/things?size=2>; rel="prev", </v1/things?offset=3&size=2>; rel="next"`},
		{"other parameters are kept", "/v1/things?sort=name&dir=desc&kind=a&kind=b&offset=2&size=2", paging.Params{Offset: 2, PageSize: 2}, 5,
			`</v1/things?dir=desc&kind=a&kind=b&size=2&sort=name>; rel="prev", </v1/things?dir=desc&kind=a&kind=b&offset=4&size=2&sort=name>; rel="next"`},
		// The link carries the size that was applied, not the one asked for.
		{"clamped size is written back", "/v1/things?size=9999", paging.Params{PageSize: 2}, 5,
			`</v1/things?offset=2&size=2>; rel="next"`},
		// A fixed-size page has no ?size= and its links do not grow one.
		{"no size parameter is added", "/things/?offset=2", paging.Params{Offset: 2, PageSize: 2}, 5,
			`</things/>; rel="prev", </things/?offset=4>; rel="next"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page, err := paging.Paginate(tc.params, fetcher(tc.rows, nil))
			require.NoError(t, err)
			r := httptest.NewRequest("GET", tc.target, nil)
			require.Equal(t, tc.want, page.LinkHeader(r.URL))
		})
	}
}

// Whatever arrives in the query, the header value stays one line with its
// targets inside their angle brackets.
func TestPage_LinkHeaderEscapesTheQuery(t *testing.T) {
	page, err := paging.Paginate(paging.Params{PageSize: 2}, fetcher(5, nil))
	require.NoError(t, err)
	u, err := url.Parse("/v1/things?size=2&q=" + url.QueryEscape("a>; rel=\"next\"\r\nX-Injected: 1, <b"))
	require.NoError(t, err)
	got := page.LinkHeader(u)
	require.NotContains(t, got, "\r")
	require.NotContains(t, got, "\n")
	require.Equal(t, 1, strings.Count(got, "<"))
	require.Equal(t, 1, strings.Count(got, ">"))
	require.True(t, strings.HasSuffix(got, `>; rel="next"`))
}

// A Page built by hand at the top of the int range must not wrap its next link
// round to the first page.
func TestPage_LinkHeaderDoesNotWrap(t *testing.T) {
	page := paging.Page[int]{Offset: math.MaxInt - 1, PageSize: 2, HasPrev: true, HasNext: true}
	r := httptest.NewRequest("GET", "/v1/things?size=2", nil)
	got := page.LinkHeader(r.URL)
	require.NotContains(t, got, `rel="next"`)
	require.Contains(t, got, `rel="prev"`)
}

func TestParseSort(t *testing.T) {
	def := paging.Sort{Key: "created", Desc: true}
	keys := []string{"created", "name"}
	for _, tc := range []struct {
		name, query string
		want        paging.Sort
		wantErr     bool
	}{
		{"nothing asked gives the default", "", def, false},
		{"key alone sorts ascending", "sort=name", paging.Sort{Key: "name"}, false},
		{"key and direction", "sort=name&dir=desc", paging.Sort{Key: "name", Desc: true}, false},
		{"explicit ascending", "sort=created&dir=asc", paging.Sort{Key: "created"}, false},
		{"direction alone applies to the default key", "dir=asc", paging.Sort{Key: "created"}, false},
		{"unknown key", "sort=password", def, true},
		{"key is matched exactly", "sort=Name", def, true},
		{"key carrying SQL", "sort=name%3B+DROP+TABLE+t", def, true},
		{"unknown direction", "sort=name&dir=down", def, true},
		{"direction is matched exactly", "sort=name&dir=DESC", def, true},
		{"empty key is not a key", "sort=&dir=desc", def, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "/?"+tc.query, nil)
			got, err := paging.ParseSort(r, def, keys...)
			require.Equal(t, tc.want, got)
			if tc.wantErr {
				require.ErrorIs(t, err, paging.ErrInvalidSort)
			} else {
				require.NoError(t, err)
			}
		})
	}
}

func TestSort_Dir(t *testing.T) {
	require.Equal(t, "asc", paging.Sort{Key: "name"}.Dir())
	require.Equal(t, "desc", paging.Sort{Key: "name", Desc: true}.Dir())
}
