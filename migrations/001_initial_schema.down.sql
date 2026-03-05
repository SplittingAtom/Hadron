DROP TRIGGER IF EXISTS trg_tickets_updated_at ON tickets;
DROP TRIGGER IF EXISTS trg_specs_updated_at ON specs;
DROP TRIGGER IF EXISTS trg_sub_projects_updated_at ON sub_projects;
DROP TRIGGER IF EXISTS trg_projects_updated_at ON projects;
DROP FUNCTION IF EXISTS update_updated_at();

DROP TABLE IF EXISTS execution_log;
DROP TABLE IF EXISTS ticket_dependencies;
DROP TABLE IF EXISTS tickets;
DROP TABLE IF EXISTS specs;
DROP TABLE IF EXISTS sub_projects;
DROP TABLE IF EXISTS projects;

DROP TYPE IF EXISTS review_status;
DROP TYPE IF EXISTS effort_level;
DROP TYPE IF EXISTS priority_level;
DROP TYPE IF EXISTS ticket_type;
DROP TYPE IF EXISTS ticket_status;
DROP TYPE IF EXISTS spec_status;
