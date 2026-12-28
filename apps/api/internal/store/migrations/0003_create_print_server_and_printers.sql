-- The one CUPS server PrintHub prints through. No row until it is configured.
CREATE TABLE print_server (
    id         INTEGER PRIMARY KEY CHECK (id = 1),
    url        TEXT NOT NULL,
    updated_at TEXT NOT NULL -- RFC 3339, UTC
) STRICT;

-- queue_name links a printer to a queue of that server; NULL means not linked.
-- CUPS ignores case in queue names.
CREATE TABLE printers (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    queue_name TEXT COLLATE NOCASE UNIQUE CHECK (queue_name IS NULL OR length(trim(queue_name)) > 0),
    created_at TEXT NOT NULL, -- RFC 3339, UTC
    updated_at TEXT NOT NULL  -- RFC 3339, UTC
) STRICT;
