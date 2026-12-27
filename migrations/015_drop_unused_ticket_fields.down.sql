-- Puts the columns back with the types and defaults they had in
-- 001_initial_schema. Their old contents are not restored: every existing
-- ticket gets the defaults, which is what the columns held before the drop.
DO $$ BEGIN
    CREATE TYPE review_status AS ENUM ('pending', 'approved', 'rejected');
EXCEPTION WHEN duplicate_object THEN NULL;
END $$;

ALTER TABLE tickets ADD COLUMN IF NOT EXISTS git_issue_url VARCHAR(500);
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS tests_passed  BOOLEAN;
ALTER TABLE tickets ADD COLUMN IF NOT EXISTS review_status review_status DEFAULT 'pending';
