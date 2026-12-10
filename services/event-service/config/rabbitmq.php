<?php

declare(strict_types=1);

return [
    'enabled' => filter_var(env('RABBITMQ_ENABLED', true), FILTER_VALIDATE_BOOLEAN),
    'host' => (string) env('RABBITMQ_HOST', 'rabbitmq'),
    'port' => (int) env('RABBITMQ_PORT', 5672),
    'user' => (string) env('RABBITMQ_USER', 'xhibia'),
    'password' => (string) env('RABBITMQ_PASSWORD', ''),
    'vhost' => (string) env('RABBITMQ_VHOST', '/'),
    'exchange' => (string) env('RABBITMQ_EXCHANGE', 'xhibia.events'),
    'timeout' => (float) env('RABBITMQ_TIMEOUT', 5.0),
];
