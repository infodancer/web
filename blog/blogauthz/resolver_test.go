package blogauthz

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/infodancer/authz"
	"github.com/infodancer/web/account"
)

// fakeStore returns canned roles per user.
type fakeStore struct {
	roles map[string][]string
}

func (f fakeStore) Roles(_ context.Context, id account.UserID, _ string) ([]string, error) {
	return f.roles[string(id)], nil
}
func (f fakeStore) Grant(context.Context, authz.Grant) error { return nil }
func (f fakeStore) Revoke(context.Context, account.UserID, string, string) error {
	return nil
}
func (f fakeStore) Holders(context.Context, string) ([]authz.Holding, bool, error) {
	return nil, false, nil
}

func identityFor(id *authz.Identity, err error) Identifier {
	return func(*http.Request) (*authz.Identity, error) { return id, err }
}

func TestNewResolverRoleMapping(t *testing.T) {
	store := fakeStore{roles: map[string][]string{
		"alice": {AuthorRole},
		"ada":   {AdminRole, AuthorRole},
		"bob":   {},
	}}
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	cases := []struct {
		user          string
		author, admin bool
	}{
		{"alice", true, false},
		{"ada", true, true},
		{"bob", false, false},
	}
	for _, c := range cases {
		r := NewResolver(identityFor(&authz.Identity{
			UserID: account.UserID(c.user), DisplayName: "Name",
		}, nil), store)
		u, err := r.Resolve(context.Background(), req)
		if err != nil {
			t.Fatalf("%s: %v", c.user, err)
		}
		if u.Author != c.author || u.Admin != c.admin {
			t.Errorf("%s: author=%v admin=%v, want %v/%v", c.user, u.Author, u.Admin, c.author, c.admin)
		}
		if u.Key != c.user {
			t.Errorf("%s: key = %q", c.user, u.Key)
		}
	}
}

func TestNewResolverAnonymousAndInvalid(t *testing.T) {
	store := fakeStore{roles: map[string][]string{"alice": {AuthorRole}}}
	req := httptest.NewRequest(http.MethodGet, "/", nil)

	// Anonymous passes through as (nil, nil).
	r := NewResolver(identityFor(nil, nil), store)
	u, err := r.Resolve(context.Background(), req)
	if err != nil || u != nil {
		t.Errorf("anonymous: %v %v", u, err)
	}

	// A present-but-invalid credential propagates the error (→ 401).
	wantErr := errors.New("bad token")
	r = NewResolver(identityFor(nil, wantErr), store)
	if _, err = r.Resolve(context.Background(), req); !errors.Is(err, wantErr) {
		t.Errorf("invalid credential err = %v", err)
	}
}
