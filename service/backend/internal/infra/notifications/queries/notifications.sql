-- name: InsertNotification :one
INSERT INTO notification (id, user_id, type, title, body, link, data, dedupe_key)
VALUES (@id, @user_id, @type, @title, @body, sqlc.narg(link), @data, sqlc.narg(dedupe_key))
ON CONFLICT (user_id, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING
RETURNING id;

-- name: TypePreferences :many
SELECT channel, enabled FROM notification_preference WHERE user_id = @user_id AND type = @type;

-- name: InsertDelivery :exec
INSERT INTO notification_delivery (notification_id, channel, next_attempt_at) VALUES (@notification_id, @channel, @next_attempt_at);

-- name: ListInbox :many
SELECT id, type, title, body, link, data, created_at, read_at
FROM notification
WHERE user_id = @user_id AND (sqlc.narg(before)::uuid IS NULL OR id < sqlc.narg(before)::uuid)
ORDER BY id DESC
LIMIT @max_items;

-- name: UnreadCount :one
SELECT count(*) FROM notification WHERE user_id = @user_id AND read_at IS NULL;

-- name: MarkRead :execrows
UPDATE notification SET read_at = @now
WHERE user_id = @user_id AND id = ANY(@ids::uuid[]) AND read_at IS NULL;

-- name: MarkAllRead :execrows
UPDATE notification SET read_at = @now WHERE user_id = @user_id AND read_at IS NULL;

-- name: UserPreferences :many
SELECT type, channel, enabled FROM notification_preference WHERE user_id = @user_id ORDER BY type, channel;

-- name: UpsertPreference :exec
INSERT INTO notification_preference (user_id, type, channel, enabled, updated_at)
VALUES (@user_id, @type, @channel, @enabled, @now)
ON CONFLICT (user_id, type, channel) DO UPDATE SET enabled = excluded.enabled, updated_at = excluded.updated_at;

-- name: ClaimDue :many
-- Claims due deliveries for one lease: rows locked by another job run are skipped, and the lease
-- (next_attempt_at in the future) keeps them from being claimed again after this commits.
WITH due AS (
    SELECT d.id FROM notification_delivery d
    WHERE d.status = 'pending' AND d.next_attempt_at <= @now
    ORDER BY d.next_attempt_at, d.id
    LIMIT @max_items
    FOR UPDATE SKIP LOCKED
)
UPDATE notification_delivery d
SET attempts = d.attempts + 1, next_attempt_at = @lease_until
FROM due, notification n
WHERE d.id = due.id AND n.id = d.notification_id
RETURNING d.id, d.channel, d.attempts, n.id AS notification_id, n.user_id, n.type, n.title, n.body, n.link, n.data;

-- name: LockDelivery :one
SELECT status, attempts FROM notification_delivery WHERE id = @id FOR UPDATE;

-- name: FinishDelivery :exec
UPDATE notification_delivery SET status = @status, finished_at = @now, last_error = sqlc.narg(last_error) WHERE id = @id;

-- name: RetryDelivery :exec
UPDATE notification_delivery SET next_attempt_at = @next_attempt_at, last_error = @last_error WHERE id = @id;

-- name: CountDue :one
SELECT count(*) FROM notification_delivery WHERE status = 'pending' AND next_attempt_at <= @now;
