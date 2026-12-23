package account_test

import (
	"errors"
	"testing"

	"github.com/infodancer/web/account"
)

func TestUserIDValidate(t *testing.T) {
	for _, id := range []account.UserID{"1", "019e3239-9185-7bae-8e7f-71c865079e81", "a b"} {
		if err := id.Validate(); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", id, err)
		}
	}
	for _, id := range []account.UserID{"", " ", " 1", "1 ", "1\n", "\t1"} {
		if err := id.Validate(); !errors.Is(err, account.ErrInvalidUserID) {
			t.Errorf("Validate(%q) = %v, want ErrInvalidUserID", id, err)
		}
	}
}

func TestValidateLegacy(t *testing.T) {
	const a, b = "https://a.example", "https://b.example"
	good := []account.LegacyIdentity{
		{Issuer: a, Subject: "s1", UserID: "1"},
		{Issuer: b, Subject: "s1", UserID: "1"}, // same person, earlier issuer
		{Issuer: a, Subject: "s1", UserID: "1"}, // exact repeat
		{Issuer: a, Subject: "s2", UserID: "2"},
	}
	if err := account.ValidateLegacy(good); err != nil {
		t.Errorf("good list refused: %v", err)
	}
	if err := account.ValidateLegacy(nil); err != nil {
		t.Errorf("empty list refused: %v", err)
	}
	for name, bad := range map[string][]account.LegacyIdentity{
		"empty issuer":  {{Subject: "s", UserID: "1"}},
		"empty subject": {{Issuer: a, UserID: "1"}},
		"empty user id": {{Issuer: a, Subject: "s"}},
		"two users":     {{Issuer: a, Subject: "s", UserID: "1"}, {Issuer: a, Subject: "s", UserID: "2"}},
	} {
		if err := account.ValidateLegacy(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
