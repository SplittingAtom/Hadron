-- The Hadron Admin role given to one person by the server's operator, for an
-- hour (HDN-139). By email, lower case: the person may never have signed in.
CREATE TABLE admin_recoveries (
    email      TEXT PRIMARY KEY,
    expires_at TIMESTAMPTZ NOT NULL
);
