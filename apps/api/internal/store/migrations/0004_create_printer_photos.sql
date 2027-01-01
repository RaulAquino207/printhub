-- data is the last column: SQLite reads a row in order, so the lists that only
-- need updated_at never go through the image.
CREATE TABLE printer_photos (
    printer_id   TEXT PRIMARY KEY REFERENCES printers (id) ON DELETE CASCADE,
    content_type TEXT NOT NULL,
    updated_at   TEXT NOT NULL, -- RFC 3339, UTC
    data         BLOB NOT NULL
) STRICT;
