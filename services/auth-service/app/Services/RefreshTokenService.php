<?php

declare(strict_types=1);

namespace App\Services;

use App\Models\RefreshToken;
use App\Models\User;
use Carbon\CarbonImmutable;

class RefreshTokenService
{
    public function issueForUser(User $user): string
    {
        $rawToken = bin2hex(random_bytes(32));
        $ttlDays = max(1, (int) config('jwt.refresh_ttl_days', 30));

        RefreshToken::query()->create([
            'user_id' => $user->id,
            'token_hash' => $this->hash($rawToken),
            'expires_at' => CarbonImmutable::now()->addDays($ttlDays),
        ]);

        return $rawToken;
    }

    public function hash(string $rawToken): string
    {
        return hash('sha256', $rawToken);
    }
}
