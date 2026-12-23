-- +goose Up

-- People are identified by the host's own user id (account.UserID), not by a
-- login's issuer and subject. An issuer is a URL that changes when a login
-- provider moves, and rows keyed on it then match nobody.
--
-- Only the host knows which user an old issuer and subject belong to, so this
-- migration makes room and AdoptLegacyUsers fills it in. A row holds one form
-- or the other. Until a row is adopted it is in no user's feed.

ALTER TABLE notify_events
    ADD COLUMN actor_user_id   TEXT CHECK (actor_user_id <> ''),
    ADD COLUMN subject_user_id TEXT CHECK (subject_user_id <> '');

-- Deleting a user finds the events they caused and the ones about them.
CREATE INDEX notify_events_actor_user_idx
    ON notify_events (actor_user_id) WHERE actor_user_id IS NOT NULL;
CREATE INDEX notify_events_subject_user_idx
    ON notify_events (subject_user_id) WHERE subject_user_id IS NOT NULL;

ALTER TABLE notify_user_notifications
    ADD COLUMN user_id TEXT CHECK (user_id <> ''),
    ALTER COLUMN recipient_issuer  DROP NOT NULL,
    ALTER COLUMN recipient_subject DROP NOT NULL,
    ADD CONSTRAINT notify_user_notifications_one_recipient_chk
        CHECK ((user_id IS NULL) = (recipient_subject IS NOT NULL)
           AND (recipient_issuer IS NULL) = (recipient_subject IS NULL)),
    ADD CONSTRAINT notify_user_notifications_user_uniq UNIQUE (event_id, user_id);

CREATE INDEX notify_user_notifications_user_feed_idx
    ON notify_user_notifications (user_id, created_at DESC, id DESC);

CREATE TABLE notify_admin_cursors (
    user_id      TEXT        PRIMARY KEY CHECK (user_id <> ''),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT 'epoch',
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- +goose Down
-- Rows already adopted have no issuer and subject to go back to: their
-- deliveries and read positions are lost.
DROP TABLE notify_admin_cursors;
DROP INDEX notify_user_notifications_user_feed_idx;
DELETE FROM notify_user_notifications WHERE user_id IS NOT NULL;
ALTER TABLE notify_user_notifications
    DROP CONSTRAINT notify_user_notifications_user_uniq,
    DROP CONSTRAINT notify_user_notifications_one_recipient_chk,
    DROP COLUMN user_id,
    ALTER COLUMN recipient_issuer  SET NOT NULL,
    ALTER COLUMN recipient_subject SET NOT NULL;
ALTER TABLE notify_events
    DROP COLUMN actor_user_id,
    DROP COLUMN subject_user_id;
