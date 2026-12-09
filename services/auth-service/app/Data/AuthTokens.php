<?php

declare(strict_types=1);

namespace App\Data;

use App\Models\User;

final readonly class AuthTokens
{
    public function __construct(
        public User $user,
        public string $accessToken,
        public string $refreshToken,
        public int $expiresIn,
    ) {}
}
