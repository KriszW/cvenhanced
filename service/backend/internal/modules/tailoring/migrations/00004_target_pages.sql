-- +goose Up

-- Optional target printed page limit asked for at tailoring creation (1..4; NULL = no limit) and
-- the measured PDF page count once rendered. Expand-only: existing rows read as NULL.
ALTER TABLE tailoring.tailoring
    ADD COLUMN target_pages INTEGER,
    ADD COLUMN page_count   INTEGER;

-- +goose Down
ALTER TABLE tailoring.tailoring
    DROP COLUMN page_count,
    DROP COLUMN target_pages;
