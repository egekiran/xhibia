<?php

declare(strict_types=1);

namespace App\Actions\Auth;

use App\Data\AuthTokens;
use App\Models\RefreshToken;
use App\Services\JwtService;
use App\Services\RefreshTokenService;
use Carbon\CarbonImmutable;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Support\Facades\DB;

final readonly class RefreshTokensAction
{
    public function __construct(
        private JwtService $jwtService,
        private RefreshTokenService $refreshTokenService,
    ) {}

    /**
     * @throws AuthenticationException
     */
    public function execute(string $rawRefreshToken): AuthTokens
    {
        return DB::transaction(function () use ($rawRefreshToken): AuthTokens {
            $tokenHash = $this->refreshTokenService->hash($rawRefreshToken);

            $storedToken = RefreshToken::query()
                ->with('user')
                ->where('token_hash', $tokenHash)
                ->lockForUpdate()
                ->first();

            if ($storedToken === null || ! $storedToken->isUsable()) {
                throw new AuthenticationException('Invalid or expired refresh token.');
            }

            $user = $storedToken->user;
            if (! $user->is_active) {
                throw new AuthenticationException('Account is inactive.');
            }

            $storedToken->update([
                'revoked_at' => CarbonImmutable::now(),
            ]);

            return new AuthTokens(
                user: $user,
                accessToken: $this->jwtService->issueAccessToken($user),
                refreshToken: $this->refreshTokenService->issueForUser($user),
                expiresIn: $this->jwtService->accessTokenTtlSeconds(),
            );
        });
    }
}
