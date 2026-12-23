# notify

A reusable notification system for websites in the infodancer ecosystem.

A host site records **events** — usually from user actions, such as a new
account being created — as small, flexible objects in PostgreSQL. **Admins**
(the primary audience) see them in a bell + feed; **users** (a later phase) will
see a personalized subset and opt into email per type.

Built on Go + [infodancer/ui](https://github.com/infodancer/ui) (HTMX), pgx v5,
and goose. The producer surface is intentionally tiny so dropping notify into a
site is a few lines of wiring plus one line at each event point.

## Status

| Phase | Scope | State |
|-------|-------|-------|
| 1 | Producer (`Emitter`/`Event`) + schema + store | **done** |
| 2 | Admin UI (bell + feed), mountable | **done** |
| 3 | Outbound webhook forwarder (central aggregation) | deferred |
| 4 | User UI (per-user notifications, read/dismiss) | deferred |
| 5 | Email delivery, opt-in per type | deferred |

## Producing events

```go
import "github.com/infodancer/web/notify"

// once, at startup, on the host's pgx pool:
if err := notify.Migrate(ctx, pool); err != nil { /* ... */ }
store := notify.NewStore(pool)
emitter, drain := notify.NewAsyncEmitter(store, slog.Default(), notify.AsyncOpts{Buffer: 256})
defer drain(context.Background()) // flush on shutdown

// at each event point — never blocks, never fails the user flow:
_ = emitter.Emit(ctx, notify.Event{
    Type:   "user.created",
    Source: "osg",
    Title:  "New account: " + name,
    Link:   "https://osg.example/admin/users/" + handle,
    Actor:  &notify.Identity{UserID: userID, Label: email},
    Payload: map[string]any{"handle": handle},
})
```

The default async emitter is **best-effort**: it never blocks the request path
and a delivery failure is logged, not returned. Use `NewSyncEmitter` only when
you want the write in your own request path or transaction.

`Link` is the optional click-through target: the feed renders the title as an
anchor to it. It must be an **absolute** `http(s)` URL (producers and feeds may
live on different origins); anything else is rejected at the write path with
`ErrInvalidLink`. Leave it empty when the event has nothing to link to.

## Reading (admin)

```go
feed, _ := store.AdminFeed(ctx, notify.Filter{Type: "user.created", Limit: 25})
all, _ := store.AdminFeed(ctx, notify.Filter{AllAudiences: true})  // full activity firehose
unread, _ := store.AdminUnreadCount(ctx, admin)        // count since the admin's cursor
_ = store.AdminMarkSeen(ctx, admin, feed[0].CreatedAt) // advance the cursor (monotonic)
```

`AdminFeed` returns the curated **admin-audience** stream by default. Set
`Filter.AllAudiences` for the **full activity** view across every audience — the
admin feed page exposes both as a scope toggle. The unread count stays scoped to
the admin-audience stream, so the bell badge tracks the curated events, not every
user event.

## Mounting the admin UI

The `admin` subpackage is a mountable bell + feed. It owns no authentication —
the host gates access (mount behind its own admin RBAC) and supplies a resolver
that returns the current admin identity, or `false` to deny.

```go
import "github.com/infodancer/web/notify/admin"

h, err := admin.New(admin.Config{
    Store:    store,                       // *notify.Store
    SiteName: "Old School Gamers",
    BasePath: "/admin/notifications",
    Resolver: admin.ResolverFunc(func(r *http.Request) (account.UserID, bool) {
        id, ok := currentAdmin(r)           // host's own auth + role check
        if !ok { return "", false }
        return id.UserID, true
    }),
    // Chrome (optional) injects the host's own nav/footer/meta/analytics per
    // request as a ui.DocumentData; the feed page renders through ui/document
    // so it matches the rest of the site. nil falls back to a brand chrome
    // derived from SiteName/HomeURL, so a standalone mount still renders.
    Chrome: func(r *http.Request) ui.DocumentData { return site.Chrome(r) },
})
if err != nil { /* ... */ }
mux.Handle("/admin/notifications/", http.StripPrefix("/admin/notifications", h.Routes()))
```

Routes (relative to `BasePath`): `GET /` (feed page, or a fragment for htmx
requests), `GET /bell` (self-contained unread-count anchor), `GET /bell/count`
(bare unread number), `POST /seen` (advance the read cursor), and
`GET /static/...` (bundled CSS + vendored htmx).

**The bell is the host's to place.** The feed page renders through `ui/document`,
where the host owns the nav — so notify no longer draws the bell itself. There
are two ways to embed it, matching how your nav is built:

*Self-contained anchor* — embed the `GET /bell` fragment (a full `<a>` with icon
and count) wherever your menu bar lives, refreshing on the `notify:read` event
that `POST /seen` fires (so "Mark all read" updates it live):

```html
<span id="notify-bell"
      hx-get="/admin/notifications/bell"
      hx-trigger="load, every 30s, notify:read from:body"></span>
```

*infodancer/ui nav badge* — if your nav is built from `ui.MenuItem`s, give the
bell item a `ui.Badge` whose `PollURL` points at `GET /bell/count` (the bare
number, which drops into the badge span's innerHTML). ui's `ui/nav-glyph` already
polls it on `load` and every 30s:

```go
bell.Badge = &ui.Badge{Label: "Notifications", PollURL: "/admin/notifications/bell/count"}
```

For a quick local look, `notifyctl serve` mounts the UI with auth stubbed
(**dev only** — every visitor is admin).

## CLI

```
notifyctl migrate     # apply the schema
notifyctl emit-test   # insert a sample event
notifyctl feed-dump   # print the recent admin feed as JSON
notifyctl serve       # dev-only: mount the admin UI (auth stubbed)
```

DSN via `NOTIFY_DATABASE_URL` (falling back to `DATABASE_URL`); `serve` address
via `NOTIFY_ADDR` (default `:8099`).

## Development

```
task test              # all tests (race + goleak); Postgres-backed ones skip without WEB_TEST_PG
task generate          # regenerate db/ from db/queries.sql via sqlc
task check             # fmt, vet, lint, test, vulncheck
```

See [DESIGN.md](DESIGN.md) for architecture and rationale.

## Deleting a user

`notify.Deleter` is one step of a
[`deletion.Run`](https://pkg.go.dev/github.com/infodancer/web/account/deletion).
It removes what was delivered to the user and their read position, and every
event they caused or that is about them, from everyone's feed. An event's title
and payload are the host's free text and may name the person, so notify does not
keep them. If the host writes one user's name into an event caused by another,
the host has to clean that up in a step of its own.

## Upgrading from v0.3

v0.3 named people by issuer and subject. v0.4 uses the host's user id, so
`Identity` has a `UserID`, the store's per-user methods and the admin resolver
take an `account.UserID`, and an empty or padded id is an error.

**Old notifications are in nobody's feed until the host adopts them.** Right
after `notify.Migrate`, pass every pair ever used as an identity:

```go
moved, unmatched, err := notify.AdoptLegacyUsers(ctx, pool, []account.LegacyIdentity{
    {Issuer: iss, Subject: sub, UserID: userID},
    // ... one per user for each login and each scheme of the host's own
})
```

It is safe to call on every start. Converted rows cannot go back to v0.3.
