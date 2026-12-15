-- Per-viewer refusals of the concurrent stream limit, aggregated per minute
-- so the owner notice can report how many happened in the last 24 hours
-- without writing a row per refused request forever.
CREATE TABLE stream_limit_refusals (
  viewer_name text NOT NULL,
  bucket_start timestamptz NOT NULL,
  refusals integer NOT NULL,
  PRIMARY KEY (viewer_name, bucket_start)
);

CREATE INDEX stream_limit_refusals_bucket_idx ON stream_limit_refusals(bucket_start);
