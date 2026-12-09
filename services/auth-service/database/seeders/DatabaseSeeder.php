<?php

declare(strict_types=1);

namespace Database\Seeders;

use App\Enums\UserRole;
use App\Models\User;
use Illuminate\Database\Seeder;
use RuntimeException;

class DatabaseSeeder extends Seeder
{
    public function run(): void
    {
        $name = (string) config('auth_service.super_admin.name');
        $email = (string) config('auth_service.super_admin.email');
        $password = (string) config('auth_service.super_admin.password');

        if ($email === '' || $password === '') {
            throw new RuntimeException(
                'SUPER_ADMIN_EMAIL and SUPER_ADMIN_PASSWORD must be configured before seeding.'
            );
        }

        User::query()->firstOrCreate(
            ['email' => strtolower(trim($email))],
            [
                'name' => $name !== '' ? $name : 'Xhibia Super Admin',
                'password' => $password,
                'role' => UserRole::SuperAdmin,
                'event_id' => null,
                'is_active' => true,
            ],
        );
    }
}
