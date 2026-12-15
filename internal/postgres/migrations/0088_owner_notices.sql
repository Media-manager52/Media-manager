-- Owner notices: deduplicate deliveries per notice and day, and remember when
-- an indexer started failing so the "failing for 1 hour" notice is truthful.
ALTER TABLE indexer_budget_state ADD COLUMN failing_since timestamptz;

CREATE TABLE owner_notice_sends (
  notice_key text NOT NULL,
  sent_on date NOT NULL,
  sent_at timestamptz NOT NULL,
  PRIMARY KEY (notice_key, sent_on)
);
