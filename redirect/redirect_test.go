package redirect_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/infodancer/web/pgtest"
	"github.com/infodancer/web/redirect"
)

// newModule builds a migrated module against a fresh database from pgtest; the
// test skips when WEB_TEST_PG is unset.
func newModule(t *testing.T) *redirect.Module {
	t.Helper()
	m, err := redirect.New(redirect.Config{DB: pgtest.Pool(t), AutoMigrate: true})
	require.NoError(t, err)
	return m
}

func lookup(t *testing.T, m *redirect.Module, path string) string {
	t.Helper()
	r, err := m.Lookup(context.Background(), path)
	require.NoError(t, err, path)
	return r.To
}

func requireNone(t *testing.T, m *redirect.Module, path string) {
	t.Helper()
	_, err := m.Lookup(context.Background(), path)
	require.ErrorIs(t, err, redirect.ErrNotFound, path)
}

func TestNewRequiresDB(t *testing.T) {
	_, err := redirect.New(redirect.Config{})
	require.Error(t, err)
}

func TestAddAndLookup(t *testing.T) {
	m := newModule(t)
	ctx := context.Background()
	before := time.Now().Add(-time.Minute)

	require.NoError(t, m.Add(ctx, "/notes/old-title", "/notes/new-title"))
	r, err := m.Lookup(ctx, "/notes/old-title")
	require.NoError(t, err)
	require.Equal(t, "/notes/old-title", r.From)
	require.Equal(t, "/notes/new-title", r.To)
	require.True(t, r.CreatedAt.After(before), "the creation date is recorded")

	requireNone(t, m, "/notes/new-title")
	requireNone(t, m, "/notes/never-was")
	requireNone(t, m, "/notes/OLD-TITLE")
	requireNone(t, m, "/notes/old-title/")
}

// TestChainsCollapse: a page that moves twice still answers its first path in
// one hop.
func TestChainsCollapse(t *testing.T) {
	m := newModule(t)
	ctx := context.Background()

	require.NoError(t, m.Add(ctx, "/a", "/b"))
	require.NoError(t, m.Add(ctx, "/b", "/c"))
	require.Equal(t, "/c", lookup(t, m, "/a"))
	require.Equal(t, "/c", lookup(t, m, "/b"))

	require.NoError(t, m.Add(ctx, "/c", "/d"))
	require.Equal(t, "/d", lookup(t, m, "/a"))
	require.Equal(t, "/d", lookup(t, m, "/b"))
	require.Equal(t, "/d", lookup(t, m, "/c"))
}

// TestMovingBackRemovesTheLoop: a page that moves back to an old path takes
// that path out of the table, since it is live again.
func TestMovingBackRemovesTheLoop(t *testing.T) {
	m := newModule(t)
	ctx := context.Background()

	require.NoError(t, m.Add(ctx, "/a", "/b"))
	require.NoError(t, m.Add(ctx, "/b", "/a"))
	requireNone(t, m, "/a")
	require.Equal(t, "/a", lookup(t, m, "/b"))

	// Through a longer chain too.
	require.NoError(t, m.Add(ctx, "/a", "/c"))
	require.Equal(t, "/c", lookup(t, m, "/a"))
	require.Equal(t, "/c", lookup(t, m, "/b"))
	require.NoError(t, m.Add(ctx, "/c", "/b"))
	require.Equal(t, "/b", lookup(t, m, "/a"))
	require.Equal(t, "/b", lookup(t, m, "/c"))
	requireNone(t, m, "/b")
}

// TestAddAgainReplaces: re-adding an old path points it at the new target and
// restamps it.
func TestAddAgainReplaces(t *testing.T) {
	m := newModule(t)
	ctx := context.Background()

	require.NoError(t, m.Add(ctx, "/a", "/b"))
	first, err := m.Lookup(ctx, "/a")
	require.NoError(t, err)
	require.NoError(t, m.Add(ctx, "/a", "/z"))
	second, err := m.Lookup(ctx, "/a")
	require.NoError(t, err)
	require.Equal(t, "/z", second.To)
	require.False(t, second.CreatedAt.Before(first.CreatedAt))
}

// TestPathsAreValidated: only clean, same-host absolute paths are stored, so a
// redirect can never send a visitor off the site.
func TestPathsAreValidated(t *testing.T) {
	m := newModule(t)
	ctx := context.Background()

	bad := []string{
		"",
		"relative",
		"//evil.example/x",
		"/\\evil.example",
		"/a\\b",
		"https://evil.example/x",
		"/a?b=1",
		"/a#frag",
		"/a b",
		"/a\tb",
		"/a\nb",
		"/a\x00b",
		"/café",
		"/a/../b",
		"/a/./b",
		"/a/..",
		"/a//b",
		"/a%zz",
		"/" + strings.Repeat("x", 2048),
	}
	for _, p := range bad {
		require.ErrorIs(t, m.Add(ctx, p, "/fine"), redirect.ErrInvalidPath, "old %q", p)
		require.ErrorIs(t, m.Add(ctx, "/fine", p), redirect.ErrInvalidPath, "new %q", p)
		requireNone(t, m, p)
	}
	require.ErrorIs(t, m.Add(ctx, "/same", "/same"), redirect.ErrInvalidPath, "a path cannot redirect to itself")
	requireNone(t, m, "/fine")

	good := []string{"/", "/a", "/a/", "/a/b-c_d.e~f", "/caf%C3%A9", "/a%2Fb", "/a:b@c!$&'()*+,;="}
	for _, p := range good {
		require.NoError(t, m.Add(ctx, p, "/target"), p)
		require.Equal(t, "/target", lookup(t, m, p))
	}
}
