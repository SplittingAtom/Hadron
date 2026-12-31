-- The projects and keys that provisioning keys made stay.
ALTER TABLE project_api_keys DROP COLUMN provisioned_by;
DROP TABLE provisioning_keys;
