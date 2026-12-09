<?php

declare(strict_types=1);

namespace Tests\Feature\Auth;

use App\Enums\UserRole;
use App\Models\User;
use App\Services\JwtService;
use Firebase\JWT\JWT;
use Illuminate\Support\Carbon;
use Illuminate\Support\Str;

class MeTest extends AuthTestCase
{
    public function test_me_returns_authenticated_user_with_valid_jwt(): void
    {
        $eventId = Str::uuid()->toString();
        $user = User::factory()->withRole(UserRole::Kiosk, $eventId)->create();

        $accessToken = app(JwtService::class)->issueAccessToken($user);

        $this->withToken($accessToken)
            ->getJson('/api/v1/auth/me')
            ->assertOk()
            ->assertJsonPath('data.id', $user->id)
            ->assertJsonPath('data.email', $user->email)
            ->assertJsonPath('data.role', UserRole::Kiosk->value)
            ->assertJsonPath('data.event_id', $eventId)
            ->assertJsonPath('data.is_active', true);
    }

    public function test_me_rejects_missing_or_malformed_jwt(): void
    {
        $this->getJson('/api/v1/auth/me')->assertUnauthorized();

        $this->withToken('not-a-valid-jwt')
            ->getJson('/api/v1/auth/me')
            ->assertUnauthorized();
    }

    public function test_me_rejects_jwt_signed_with_wrong_private_key(): void
    {
        $user = User::factory()->create();
        [$otherPrivateKey] = self::generateRsaKeyPair();

        $forgedToken = JWT::encode([
            'sub' => $user->id,
            'email' => $user->email,
            'role' => $user->role->value,
            'event_id' => null,
            'iss' => 'xhibia-auth',
            'iat' => Carbon::now()->getTimestamp(),
            'exp' => Carbon::now()->addMinutes(15)->getTimestamp(),
        ], $otherPrivateKey, 'RS256');

        $this->withToken($forgedToken)
            ->getJson('/api/v1/auth/me')
            ->assertUnauthorized();
    }

    public function test_me_rejects_expired_jwt(): void
    {
        $user = User::factory()->create();
        $accessToken = app(JwtService::class)->issueAccessToken($user);

        $this->travel(16)->minutes();

        $this->withToken($accessToken)
            ->getJson('/api/v1/auth/me')
            ->assertUnauthorized();
    }

    public function test_me_rejects_inactive_user_even_with_valid_jwt(): void
    {
        $user = User::factory()->create(['is_active' => true]);
        $accessToken = app(JwtService::class)->issueAccessToken($user);

        $user->update(['is_active' => false]);

        $this->withToken($accessToken)
            ->getJson('/api/v1/auth/me')
            ->assertUnauthorized();
    }
}
