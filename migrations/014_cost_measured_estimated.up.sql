-- Measured and estimated cost (Hadron v0.2, R9).
--
-- A ticket's cost (tickets.cost, JSONB) keeps its totals in tokens_in,
-- tokens_out and dollars, and now also says how much of each was measured and
-- how much was estimated:
--
--   {"tokens_in": 1200, "tokens_out": 300, "dollars": 0.45, "model": "m",
--    "measured":  {"tokens_in": 0,    "tokens_out": 0,   "dollars": 0},
--    "estimated": {"tokens_in": 1200, "tokens_out": 300, "dollars": 0.45}}
--
-- Every figure recorded before this migration is marked estimated: until now
-- nothing said where a figure came from, and most were agents' round guesses.
--
-- The trigger is switched off so that the rewrite does not stamp every ticket
-- that has a cost as updated now.
ALTER TABLE tickets DISABLE TRIGGER trg_tickets_updated_at;
UPDATE tickets
   SET cost = cost || jsonb_build_object(
           'measured', jsonb_build_object('tokens_in', 0, 'tokens_out', 0, 'dollars', 0),
           'estimated', jsonb_build_object(
               'tokens_in',  COALESCE((cost->>'tokens_in')::bigint, 0),
               'tokens_out', COALESCE((cost->>'tokens_out')::bigint, 0),
               'dollars',    COALESCE((cost->>'dollars')::numeric, 0)))
 WHERE jsonb_typeof(cost) = 'object';
ALTER TABLE tickets ENABLE TRIGGER trg_tickets_updated_at;
