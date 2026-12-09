<?php

declare(strict_types=1);

namespace Tests\Feature\Auth;

use App\Models\RefreshToken;
use App\Models\User;
use Carbon\CarbonImmutable;

class RefreshAndLogoutTest extends AuthTestCase
{
    public function test_refresh_rotates_tokens_and_revokes_old_refresh_token(): void
    {
        User::factory()->create([
            'email' => 'rotator@example.com',
            'password' => 'StrongPass123!',
        ]);

        $loginResponse = $this->postJson('/api/v1/auth/login', [
            'email' => 'rotator@example.com',
            'password' => 'StrongPass123!',
        ])->assertOk();

        $originalRefreshToken = (string) $loginResponse->json('data.refresh_token');

        $refreshResponse = $this->postJson('/api/v1/auth/refresh', [
            'refresh_token' => $originalRefreshToken,
        ])->assertOk();

        $rotatedRefreshToken = (string) $refreshResponse->json('data.refresh_token');
        $newAccessToken = (string) $refreshResponse->json('data.access_token');

        $this->assertNotSame($originalRefreshToken, $rotatedRefreshToken);
        $this->assertNotEmpty($newAccessToken);

        $oldRecord = RefreshToken::query()
            ->where('token_hash', hash('sha256', $originalRefreshToken))
            ->firstOrFail();
        $this->assertNotNull($oldRecord->revoked_at);

        $newRecord = RefreshToken::query()
            ->where('token_hash', hash('sha256', $rotatedRefreshToken))
            ->firstOrFail();
        $this->assertNull($newRecord->revoked_at);

        // Reusing the rotated (revoked) refresh token must be rejected.
        $this->postJson('/api/v1/auth/refresh', [
            'refresh_token' => $originalRefreshToken,
        ])->assertUnauthorized();

        // The new access token works on protected endpoints.
        $this->withToken($newAccessToken)
            ->getJson('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.email', 'rotator@example.com');
    }

    public function test_refresh_rejects_expired_and_unknown_tokens(): void
    {
        $user = User::factory()->create();
        $rawExpiredToken = bin2hex(random_bytes(32));

        RefreshToken::query()->create([
            'user_id' => $user->id,
            'token_hash' => hash('sha256', $rawExpiredToken),
            'expires_at' => CarbonImmutable::now()->subMinute(),
        ]);

        $this->postJson('/api/v1/auth/refresh', [
            'refresh_token' => $rawExpiredToken,
        ])->assertUnauthorized();

        $this->postJson('/api/v1/auth/refresh', [
            'refresh_token' => 'non-existent-refresh-token',
        ])->assertUnauthorized();
    }

    public function test_logout_revokes_refresh_token(): void
    {
        User::factory()->create([
            'email' => 'logout@example.com',
            'password' => 'StrongPass123!',
        ]);

        $loginResponse = $this->postJson('/api/v1/auth/login', [
            'email' => 'logout@example.com',
            'password' => 'StrongPass123!',
        ])->assertOk();

        $refreshToken = (string) $loginResponse->json('data.refresh_token');

        $this->postJson('/api/v1/auth/logout', [
            'refresh_token' => $refreshToken,
        ])
            ->assertOk()
            ->assertJsonPath('message', 'Logged out successfully.');

        $this->postJson('/api/v1/auth/refresh', [
            'refresh_token' => $refreshToken,
        ])->assertUnauthorized();
    }
}
