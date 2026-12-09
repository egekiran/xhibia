<?php

declare(strict_types=1);

namespace App\Actions\Auth;

use App\Models\RefreshToken;
use App\Services\RefreshTokenService;
use Carbon\CarbonImmutable;

final readonly class LogoutUserAction
{
    public function __construct(
        private RefreshTokenService $refreshTokenService,
    ) {}

    public function execute(string $rawRefreshToken): void
    {
        RefreshToken::query()
            ->where('token_hash', $this->refreshTokenService->hash($rawRefreshToken))
            ->whereNull('revoked_at')
            ->update([
                'revoked_at' => CarbonImmutable::now(),
            ]);
    }
}
