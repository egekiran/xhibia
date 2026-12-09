<?php

declare(strict_types=1);

return [
    'issuer' => (string) env('JWT_ISSUER', 'xhibia-auth'),
    'public_key' => env('JWT_PUBLIC_KEY'),
    'public_key_url' => (string) env('AUTH_SERVICE_PUBLIC_KEY_URL', 'http://auth-service:8001/api/v1/auth/public-key'),
    'public_key_cache_ttl' => (int) env('JWT_PUBLIC_KEY_CACHE_TTL', 3600),
    'http_timeout_seconds' => (int) env('JWT_PUBLIC_KEY_HTTP_TIMEOUT', 5),
];
