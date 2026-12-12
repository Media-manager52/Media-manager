#!/usr/bin/env bash
# Sizes the throwaway CI test database for parallel schema tests and waits
# until it is back. Parallel groups dropping whole test schemas at once need
# more than the default lock table (64 locks per transaction), and parallel
# test processes with their own pools can need more than the default 100
# connections. Service containers cannot take server flags, so the settings
# are written with ALTER SYSTEM and the container is restarted.
# Usage: POSTGRES_CONTAINER=<id> scripts/ci/size-test-postgres.sh
set -eu
: "${POSTGRES_CONTAINER:?POSTGRES_CONTAINER is required}"
docker exec "$POSTGRES_CONTAINER" psql -U media_manager -d media_manager_test -c "ALTER SYSTEM SET max_locks_per_transaction = 1024"
docker exec "$POSTGRES_CONTAINER" psql -U media_manager -d media_manager_test -c "ALTER SYSTEM SET max_connections = 400"
docker restart "$POSTGRES_CONTAINER"
for attempt in $(seq 1 60); do
  if docker exec "$POSTGRES_CONTAINER" pg_isready -U media_manager -d media_manager_test -h 127.0.0.1 >/dev/null 2>&1; then
    if docker exec "$POSTGRES_CONTAINER" psql -U media_manager -d media_manager_test -Atc "SHOW max_locks_per_transaction" 2>/dev/null | grep -qx 1024; then
      exit 0
    fi
  fi
  sleep 1
done
echo "test database did not come back after restart" >&2
exit 1
