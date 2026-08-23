#!/bin/sh
# Runs once, the first time the Postgres container initialises its data.
# Creates the database the tests use, so they can wipe tables freely without
# touching your development data.
set -e
psql -v ON_ERROR_STOP=1 --username "$POSTGRES_USER" --dbname "$POSTGRES_DB" <<-SQL
    CREATE DATABASE ${POSTGRES_DB}_test OWNER ${POSTGRES_USER};
SQL
