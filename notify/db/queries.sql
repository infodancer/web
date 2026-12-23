-- InsertEvent appends one event to the append-only log. created_at is set by
-- the database so ordering is consistent across producers.
-- name: InsertEvent :one
INSERT INTO notify_events (
    source, type, title, severity, audience,
    actor_user_id, actor_label, subject_user_id, payload, link
) VALUES (
    $1, $2, $3, $4, $5,
    $6, $7, $8, $9, $10
)
RETURNING id, created_at;

-- AdminFeed returns events newest-first, with optional filters and keyset
-- pagination. By default it returns only admin-audience events (the curated
-- admin stream); pass all_audiences = true for the full activity firehose
-- across every audience. A NULL filter argument means "no constraint"; pass a
-- non-zero before_id to fetch the page strictly older than that id.
-- name: AdminFeed :many
SELECT
    id, source, type, title, severity, audience,
    actor_user_id, actor_label, subject_user_id, payload, created_at, link
FROM notify_events
WHERE (sqlc.arg('all_audiences')::bool OR audience = 'admin')
  AND (sqlc.narg('source')::text   IS NULL OR source   = sqlc.narg('source'))
  AND (sqlc.narg('type')::text     IS NULL OR type     = sqlc.narg('type'))
  AND (sqlc.narg('severity')::text IS NULL OR severity = sqlc.narg('severity'))
  AND (sqlc.narg('since')::timestamptz IS NULL OR created_at >= sqlc.narg('since'))
  AND (sqlc.narg('until')::timestamptz IS NULL OR created_at <= sqlc.narg('until'))
  AND (sqlc.narg('before_id')::bigint  IS NULL OR id < sqlc.narg('before_id'))
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg('lim');

-- AdminUnreadCount counts admin events newer than the given cursor instant.
-- name: AdminUnreadCount :one
SELECT count(*)
FROM notify_events
WHERE audience = 'admin'
  AND created_at > sqlc.arg('cursor');

-- AdminCursor returns the admin's last_seen_at, or no rows if never seen.
-- name: AdminCursor :one
SELECT last_seen_at
FROM notify_admin_cursors
WHERE user_id = $1;

-- AdminMarkSeen advances the admin's cursor monotonically; it never moves
-- backwards, so a stale request cannot un-see newer events.
-- name: AdminMarkSeen :exec
INSERT INTO notify_admin_cursors (user_id, last_seen_at, updated_at)
VALUES ($1, sqlc.arg('up_to'), now())
ON CONFLICT (user_id) DO UPDATE
SET last_seen_at = greatest(notify_admin_cursors.last_seen_at, excluded.last_seen_at),
    updated_at   = now();

-- InsertUserNotification fans one event out to one recipient. Idempotent: a
-- redundant Emit (same event, same recipient) is a no-op, so the fan-out can be
-- retried without double-delivering.
-- name: InsertUserNotification :exec
INSERT INTO notify_user_notifications (event_id, user_id)
VALUES (sqlc.arg('event_id'), sqlc.arg('user_id')::text)
ON CONFLICT (event_id, user_id) DO NOTHING;

-- UserFeed returns one recipient's notifications newest-first, joined to the
-- underlying event, excluding dismissed rows. Keyset pagination is over the
-- event id (a recipient holds at most one row per event), matching the admin
-- feed's cursor shape.
-- name: UserFeed :many
SELECT
    e.id, e.source, e.type, e.title, e.severity, e.audience,
    e.actor_user_id, e.actor_label, e.subject_user_id, e.payload, e.created_at, e.link,
    n.read_at, n.dismissed_at
FROM notify_user_notifications n
JOIN notify_events e ON e.id = n.event_id
WHERE n.user_id = sqlc.arg('user_id')::text
  AND n.dismissed_at IS NULL
  AND (sqlc.narg('before_id')::bigint IS NULL OR e.id < sqlc.narg('before_id'))
ORDER BY e.created_at DESC, e.id DESC
LIMIT sqlc.arg('lim');

-- UserUnreadCount counts a recipient's notifications that are neither read nor
-- dismissed — the number for an unread badge.
-- name: UserUnreadCount :one
SELECT count(*)
FROM notify_user_notifications
WHERE user_id = sqlc.arg('user_id')::text
  AND read_at IS NULL AND dismissed_at IS NULL;

-- MarkUserRead stamps read_at for one recipient's view of one event. COALESCE
-- keeps the first read instant, so re-marking is a no-op.
-- name: MarkUserRead :exec
UPDATE notify_user_notifications
SET read_at = COALESCE(read_at, now())
WHERE user_id = sqlc.arg('user_id')::text AND event_id = sqlc.arg('event_id');

-- DismissUser stamps dismissed_at for one recipient's view of one event,
-- removing it from the feed and the unread count. COALESCE keeps the first
-- dismissal instant.
-- name: DismissUser :exec
UPDATE notify_user_notifications
SET dismissed_at = COALESCE(dismissed_at, now())
WHERE user_id = sqlc.arg('user_id')::text AND event_id = sqlc.arg('event_id');

-- The remaining queries are DeleteUser and AdoptLegacyUsers.

-- DeleteUserDeliveries removes a user's own deliveries, and everyone's delivery
-- of an event the user caused or is the subject of.
-- name: DeleteUserDeliveries :execrows
DELETE FROM notify_user_notifications n
WHERE n.user_id = sqlc.arg('user_id')::text
   OR n.event_id IN (
        SELECT e.id FROM notify_events e
        WHERE e.actor_user_id = sqlc.arg('user_id')::text
           OR e.subject_user_id = sqlc.arg('user_id')::text);

-- name: DeleteUserEvents :execrows
DELETE FROM notify_events
WHERE actor_user_id = sqlc.arg('user_id')::text
   OR subject_user_id = sqlc.arg('user_id')::text;

-- name: DeleteUserCursor :execrows
DELETE FROM notify_admin_cursors WHERE user_id = $1;

-- CountLegacy counts rows still keyed on an issuer and subject.
-- name: CountLegacy :one
SELECT ((SELECT count(*) FROM notify_events
        WHERE actor_subject IS NOT NULL OR subject_subject IS NOT NULL)
     + (SELECT count(*) FROM notify_user_notifications WHERE recipient_subject IS NOT NULL)
     + (SELECT count(*) FROM notify_admin_read_cursor))::bigint AS rows;

-- name: AdoptActor :execrows
UPDATE notify_events
SET actor_user_id = sqlc.arg('user_id')::text, actor_issuer = NULL, actor_subject = NULL
WHERE actor_issuer = sqlc.arg('issuer')::text AND actor_subject = sqlc.arg('subject')::text;

-- name: AdoptSubject :execrows
UPDATE notify_events
SET subject_user_id = sqlc.arg('user_id')::text, subject_issuer = NULL, subject_subject = NULL
WHERE subject_issuer = sqlc.arg('issuer')::text AND subject_subject = sqlc.arg('subject')::text;

-- An event may already have reached this user under another login. MergeDeliveries
-- carries what the old row recorded as read or dismissed over to the row that
-- stays, and DropMergedDeliveries removes the old one.
-- name: MergeDeliveries :exec
UPDATE notify_user_notifications n
SET read_at = LEAST(n.read_at, old.read_at),
    dismissed_at = LEAST(n.dismissed_at, old.dismissed_at)
FROM notify_user_notifications old
WHERE n.user_id = sqlc.arg('user_id')::text AND n.event_id = old.event_id
  AND old.recipient_issuer = sqlc.arg('issuer')::text
  AND old.recipient_subject = sqlc.arg('subject')::text;

-- name: DropMergedDeliveries :execrows
DELETE FROM notify_user_notifications old
WHERE old.recipient_issuer = sqlc.arg('issuer')::text
  AND old.recipient_subject = sqlc.arg('subject')::text
  AND EXISTS (SELECT 1 FROM notify_user_notifications n
              WHERE n.event_id = old.event_id AND n.user_id = sqlc.arg('user_id')::text);

-- name: AdoptDeliveries :execrows
UPDATE notify_user_notifications
SET user_id = sqlc.arg('user_id')::text, recipient_issuer = NULL, recipient_subject = NULL
WHERE recipient_issuer = sqlc.arg('issuer')::text AND recipient_subject = sqlc.arg('subject')::text;

-- name: AdoptCursor :execrows
INSERT INTO notify_admin_cursors (user_id, last_seen_at)
SELECT sqlc.arg('user_id')::text, c.last_seen_at FROM notify_admin_read_cursor c
WHERE c.issuer = sqlc.arg('issuer')::text AND c.subject = sqlc.arg('subject')::text
ON CONFLICT (user_id) DO UPDATE
SET last_seen_at = greatest(notify_admin_cursors.last_seen_at, excluded.last_seen_at),
    updated_at = now();

-- name: DropLegacyCursor :exec
DELETE FROM notify_admin_read_cursor
WHERE issuer = sqlc.arg('issuer')::text AND subject = sqlc.arg('subject')::text;
