# account

The one user id every `infodancer/web` component shares, and the runner that
deletes a user from all of them at once.

## The id

`account.UserID` is the host's own identifier for a user: the primary key of its
users table, as text. A component that stores something about a user stores this
and nothing else that names them.

Issuer and subject, email address, and hashes of either stay in the host's users
table. They change when a login provider moves or a person changes address, and
anything keyed on them is orphaned when that happens.

The host must keep an id stable for the life of the account and never reuse it.

## Deleting a user

Each component that stores user data implements `deletion.Deleter`:

```go
DeleteUser(ctx context.Context, tx pgx.Tx, id account.UserID) (int64, error)
```

The host lists its components, then the tables it owns, with its users row last:

```go
steps := []deletion.Step{
    {Name: "profile", Deleter: profiles},
    {Name: "apitoken", Deleter: tokens},
    {Name: "sessions", Deleter: deletion.Func(deleteSessions)},
    {Name: "users", Deleter: deletion.Func(deleteUserRow)},
}
results, err := deletion.Run(ctx, pool, id, steps)
```

Everything happens in one transaction. If a step fails, nothing is deleted.
`deletion.Preview` does the same work, reports the same counts and rolls back.

Things to know:

- **Authorize first.** `Run` deletes whoever it is told to.
- **A request already in progress can write after its component's step has
  run.** The row it leaves belongs to an id that no longer exists and is never
  reused. A foreign key to the host's users table prevents it where one is
  possible.
- **The login is separate.** Someone who still has an account at the login
  provider can sign in again and gets a new, empty user.
- **Test it on the whole site.** Create a user with data in every component,
  delete them, and search every table for what identified them. That is the
  test that notices a component missing from the list.

## Converting a component that stored something else

`account.LegacyIdentity` pairs an old issuer and subject with the user they
belong to. A component that is moving to `UserID` takes a list of them, checks
it with `account.ValidateLegacy`, and rewrites its rows. Include one entry for
each issuer a user was known by in the past.
