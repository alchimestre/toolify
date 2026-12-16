#!/bin/sh
set -eu
env_name=${1:?usage: migrate.sh <env>}
psql "$DATABASE_URL" --file "migrations/$env_name.sql"
