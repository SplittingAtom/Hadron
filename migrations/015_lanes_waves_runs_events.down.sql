-- Drops what 015 created and nothing else. Lanes, waves, runs and events
-- recorded since are lost; tickets, specs and their logs are untouched.
-- Tables go in the reverse of the order they were created, each after the
-- tables that reference it.
DROP TABLE IF EXISTS ticket_events;
DROP TABLE IF EXISTS agent_runs;
DROP TABLE IF EXISTS lane_log;
DROP TABLE IF EXISTS wave_tickets;
DROP FUNCTION IF EXISTS wave_tickets_set_wave_open();
DROP TABLE IF EXISTS waves;
DROP FUNCTION IF EXISTS waves_sync_wave_open();
DROP TABLE IF EXISTS lanes;

ALTER TABLE projects DROP COLUMN IF EXISTS lane_seq;
