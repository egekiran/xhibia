<?php

declare(strict_types=1);

namespace App\Actions\Auth;

use App\Data\AuthTokens;
use App\Enums\UserRole;
use App\Models\User;
use App\Services\JwtService;
use App\Services\RefreshTokenService;
use Illuminate\Support\Facades\DB;

final readonly class RegisterUserAction
{
    public function __construct(
        private JwtService $jwtService,
        private RefreshTokenService $refreshTokenService,
    ) {}

    public function execute(string $name, string $email, string $password): AuthTokens
    {
        return DB::transaction(function () use ($name, $email, $password): AuthTokens {
            $user = User::query()->create([
                'name' => trim($name),
                'email' => strtolower(trim($email)),
                'password' => $password,
                'role' => UserRole::Visitor,
                'event_id' => null,
                'is_active' => true,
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
