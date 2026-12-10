# syntax=docker/dockerfile:1

# -----------------------------------------------------------------------------
# Stage 1: Install production PHP dependencies
# -----------------------------------------------------------------------------
FROM dunglas/frankenphp:1-php8.4-alpine AS vendor

COPY --from=composer:2 /usr/bin/composer /usr/bin/composer

WORKDIR /app

COPY composer.json composer.lock ./

RUN composer install \
    --no-dev \
    --no-interaction \
    --no-progress \
    --prefer-dist \
    --optimize-autoloader \
    --no-scripts \
    --ignore-platform-req=ext-mongodb \
    --ignore-platform-req=ext-sockets \
    --ignore-platform-req=ext-bcmath

# -----------------------------------------------------------------------------
# Stage 2: Production runtime (FrankenPHP on internal port 8002)
# -----------------------------------------------------------------------------
FROM dunglas/frankenphp:1-php8.4-alpine AS runtime

RUN install-php-extensions pdo_pgsql pgsql opcache mongodb sockets bcmath

WORKDIR /app

COPY --from=vendor /app/vendor ./vendor
COPY . .

COPY docker/Caddyfile /etc/caddy/Caddyfile
COPY docker/php.ini /usr/local/etc/php/conf.d/99-xhibia.ini
COPY docker/entrypoint.sh /usr/local/bin/entrypoint.sh

RUN chmod +x /usr/local/bin/entrypoint.sh \
    && mkdir -p storage/framework/cache/data \
                storage/framework/sessions \
                storage/framework/views \
                storage/logs \
                bootstrap/cache \
    && php artisan package:discover --ansi \
    && chown -R www-data:www-data storage bootstrap/cache

EXPOSE 8002

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
CMD ["frankenphp", "run", "--config", "/etc/caddy/Caddyfile"]
