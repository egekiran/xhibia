<?php

declare(strict_types=1);

namespace App\Actions\Auth;

use App\Data\AuthTokens;
use App\Models\User;
use App\Services\JwtService;
use App\Services\RefreshTokenService;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Support\Facades\Hash;

final readonly class LoginUserAction
{
    public function __construct(
        private JwtService $jwtService,
        private RefreshTokenService $refreshTokenService,
    ) {}

    /**
     * @throws AuthenticationException
     */
    public function execute(string $email, string $password): AuthTokens
    {
        $user = User::query()
            ->where('email', strtolower(trim($email)))
            ->first();

        if ($user === null || ! Hash::check($password, $user->password)) {
            throw new AuthenticationException('Invalid credentials.');
        }

        if (! $user->is_active) {
            throw new AuthenticationException('Account is inactive.');
        }

        return new AuthTokens(
            user: $user,
            accessToken: $this->jwtService->issueAccessToken($user),
            refreshToken: $this->refreshTokenService->issueForUser($user),
            expiresIn: $this->jwtService->accessTokenTtlSeconds(),
        );
    }
}
