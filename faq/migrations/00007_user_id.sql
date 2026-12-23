-- Users are identified by the host's own user id (account.UserID), not by a
-- hash of their login's issuer and subject. An issuer is a URL that changes when
-- a login provider moves, and the hash then matches nobody.
--
-- Only the host knows which user an old hash belongs to, so this migration makes
-- room and AdoptLegacyUsers fills it in. A row holds one form or the other.

-- +goose Up

ALTER TABLE faq_users
    ADD COLUMN user_id TEXT UNIQUE CHECK (user_id <> ''),
    ALTER COLUMN sub_hash DROP NOT NULL,
    ADD CONSTRAINT faq_users_one_identity_chk
        CHECK ((user_id IS NULL) <> (sub_hash IS NULL));

-- +goose Down

-- Users already adopted have no hash to go back to. They get one that no login
-- produces, so their posts keep an author but nobody can sign in as them.
ALTER TABLE faq_users DROP CONSTRAINT faq_users_one_identity_chk;
UPDATE faq_users SET sub_hash = sha256(convert_to('user:' || user_id, 'UTF8'))
    WHERE sub_hash IS NULL;
ALTER TABLE faq_users
    ALTER COLUMN sub_hash SET NOT NULL,
    DROP COLUMN user_id;
