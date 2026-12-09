<?php

declare(strict_types=1);

return [
    'super_admin' => [
        'name' => (string) env('SUPER_ADMIN_NAME', 'Xhibia Super Admin'),
        'email' => (string) env('SUPER_ADMIN_EMAIL', 'admin@xhibia.local'),
        'password' => (string) env('SUPER_ADMIN_PASSWORD', ''),
    ],
];
