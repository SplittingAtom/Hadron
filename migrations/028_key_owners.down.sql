-- The older schema knows neither whose a key is nor that one may only read, so
-- a personal or a read-only key left here would do more than it was made for.
-- They are revoked instead, and migrating up again does not bring them back.
DELETE FROM project_api_keys WHERE owner_id IS NOT NULL OR access <> 'contributor';

DROP INDEX project_api_keys_project_id_name_key;
DROP INDEX project_api_keys_owner_name_key;
ALTER TABLE project_api_keys
    DROP CONSTRAINT project_api_keys_owner_check,
    DROP CONSTRAINT project_api_keys_personal_check,
    DROP CONSTRAINT project_api_keys_access_check,
    DROP COLUMN owner_id,
    DROP COLUMN access,
    ADD CONSTRAINT project_api_keys_project_id_name_key UNIQUE (project_id, name);

ALTER TABLE users DROP COLUMN active, DROP COLUMN group_ids, DROP COLUMN checked_at, DROP COLUMN checking_until;
