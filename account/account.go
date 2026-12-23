// Package account defines the one user id that every component shares.
//
// A component stores data about a site's users but does not own the users
// table. It refers to a user by [UserID] and by nothing else: not the login
// provider's issuer and subject, not an email address, not a hash of either.
// Those belong to the host's users table and change when a login provider
// moves or a person changes address. Data keyed on them is orphaned when that
// happens, and a role grant that is orphaned locks its holder out.
//
// Package [github.com/infodancer/web/account/deletion] removes a user from
// every component in one transaction.
//
// This package uses only the standard library.
package account

import (
	"errors"
	"fmt"
	"strings"
)

// UserID is the host's identifier for one user, normally the primary key of
// its users table written as text. Components store and compare it and never
// interpret it.
//
// The host must keep it stable for the life of the account and must never give
// it to a second person. A database sequence or a UUID does both.
type UserID string

// ErrInvalidUserID is wrapped by the error [UserID.Validate] returns.
var ErrInvalidUserID = errors.New("account: invalid user id")

// Validate reports whether id can name a user. An empty id never can: a row
// stored under it would match every caller that forgot to set one. Space at
// either end is refused because such an id looks right and matches nothing.
func (id UserID) Validate() error {
	if id == "" {
		return fmt.Errorf("%w: empty", ErrInvalidUserID)
	}
	if strings.TrimSpace(string(id)) != string(id) {
		return fmt.Errorf("%w: %q has leading or trailing space", ErrInvalidUserID, string(id))
	}
	return nil
}

// LegacyIdentity pairs the issuer and subject a component used to store with
// the user they belong to. A host builds one for each row of its users table,
// and one more for each issuer the user was known by in the past, and passes
// them to a component that is converting its old rows.
type LegacyIdentity struct {
	Issuer  string
	Subject string
	UserID  UserID
}

// ValidateLegacy checks a whole list before any of it is used. Every field
// must be set, and an issuer and subject may appear twice only if they name the
// same user both times. Converting from a list that fails this could hand one
// person's data, or roles, to another.
func ValidateLegacy(ids []LegacyIdentity) error {
	type login struct{ issuer, subject string }
	seen := make(map[login]UserID, len(ids))
	for _, l := range ids {
		if l.Issuer == "" || l.Subject == "" {
			return fmt.Errorf("account: legacy identity for user %q has an empty issuer or subject", string(l.UserID))
		}
		if err := l.UserID.Validate(); err != nil {
			return fmt.Errorf("account: legacy identity: %w", err)
		}
		k := login{l.Issuer, l.Subject}
		if prev, ok := seen[k]; ok && prev != l.UserID {
			return fmt.Errorf("account: legacy identity %q at %q names two users, %q and %q",
				l.Subject, l.Issuer, string(prev), string(l.UserID))
		}
		seen[k] = l.UserID
	}
	return nil
}
