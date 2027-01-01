#!/bin/sh
# Runs once, when the database is created. Makes the role the server works
# under. It owns its database but is not a superuser: PostgreSQL skips row
# level security for superusers, and the isolation of organizers rests on it.
set -eu
psql -v ON_ERROR_STOP=1 -U "$POSTGRES_USER" -v password="$KASA_DB_PASSWORD" <<'SQL'
create role kasa login password :'password';
create database kasa owner kasa;
SQL
