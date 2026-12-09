#!/bin/sh
set -eu

mkdir -p /app/storage/keys /app/storage/logs /app/storage/framework/cache/data /app/storage/framework/sessions /app/storage/framework/views

# Generate RSA keypair automatically when neither inline keys nor key files exist.
if [ -z "${JWT_PRIVATE_KEY:-}" ] && [ ! -f "${JWT_PRIVATE_KEY_PATH:-/app/storage/keys/private.pem}" ]; then
    php /app/artisan jwt:generate-keys --no-interaction
fi

if [ "${RUN_MIGRATIONS:-false}" = "true" ]; then
    php /app/artisan migrate --force --no-interaction
fi

if [ "${RUN_SEEDER:-false}" = "true" ]; then
    php /app/artisan db:seed --force --no-interaction
fi

exec "$@"
