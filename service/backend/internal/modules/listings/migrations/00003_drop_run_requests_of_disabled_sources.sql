-- +goose Up
-- Data fix, expand-only and idempotent: a source switched off before switching off dropped its
-- run request still holds one, which would run it as soon as it is switched on again. The
-- command clears it from now on (PATCH /api/v1/sources/{key}); this clears what is left.
UPDATE listings.source SET run_requested_at = NULL WHERE NOT enabled AND run_requested_at IS NOT NULL;

-- +goose Down
-- Nothing to undo: a dropped request of a switched-off source is not restored.