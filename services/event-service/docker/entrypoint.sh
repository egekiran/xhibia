#!/bin/sh
set -eu

mkdir -p /app/storage/logs /app/storage/framework/cache/data /app/storage/framework/sessions /app/storage/framework/views

if [ "${RUN_MIGRATIONS:-false}" = "true" ]; then
    php /app/artisan migrate --force --no-interaction
    php /app/artisan catalog:ensure-indexes --no-interaction
fi

exec "$@"
