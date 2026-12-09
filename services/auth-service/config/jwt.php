<?php

declare(strict_types=1);

return [
    'issuer' => (string) env('JWT_ISSUER', 'xhibia-auth'),
    'access_ttl_minutes' => (int) env('JWT_ACCESS_TTL_MINUTES', 15),
    'refresh_ttl_days' => (int) env('JWT_REFRESH_TTL_DAYS', 30),

    'private_key' => env('JWT_PRIVATE_KEY'),
    'public_key' => env('JWT_PUBLIC_KEY'),

    'private_key_path' => (string) env('JWT_PRIVATE_KEY_PATH', 'storage/keys/private.pem'),
    'public_key_path' => (string) env('JWT_PUBLIC_KEY_PATH', 'storage/keys/public.pem'),
];
