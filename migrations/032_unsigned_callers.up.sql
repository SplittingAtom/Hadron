-- Unsigned callers (HDN-152): what requests with neither a session nor a key
-- still get while sign-in is optional, and would not once it is required. One
-- row per route and client, so it grows with neither the requests nor time. It
-- names no person, address or key.
CREATE TABLE unsigned_callers (
    client     TEXT NOT NULL,
    route      TEXT NOT NULL,
    method     TEXT NOT NULL,
    requests   BIGINT NOT NULL,
    first_seen TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (client, route, method)
);
