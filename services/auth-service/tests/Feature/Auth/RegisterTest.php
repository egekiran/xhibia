<?php

declare(strict_types=1);

namespace Tests\Feature\Auth;

use App\Enums\UserRole;
use App\Models\RefreshToken;
use App\Models\User;
use Firebase\JWT\JWT;
use Firebase\JWT\Key;

class RegisterTest extends AuthTestCase
{
    public function test_register_creates_visitor_and_returns_valid_rs256_tokens(): void
    {
        $response = $this->postJson('/api/v1/auth/register', [
            'name' => 'Jane Visitor',
            'email' => 'Jane.Visitor@Example.COM',
            'password' => 'SecurePass123!',
            'role' => UserRole::SuperAdmin->value,
        ]);

        $response
            ->assertCreated()
            ->assertJsonStructure([
                'data' => [
                    'token_type',
                    'access_token',
                    'expires_in',
                    'refresh_token',
                    'user' => [
                        'id',
                        'name',
                        'email',
                        'role',
                        'event_id',
                        'is_active',
                        'created_at',
                        'updated_at',
                    ],
                ],
            ])
            ->assertJsonPath('data.token_type', 'Bearer')
            ->assertJsonPath('data.expires_in', 900)
            ->assertJsonPath('data.user.email', 'jane.visitor@example.com')
            ->assertJsonPath('data.user.role', UserRole::Visitor->value)
            ->assertJsonPath('data.user.event_id', null)
            ->assertJsonPath('data.user.is_active', true);

        $user = User::query()->where('email', 'jane.visitor@example.com')->firstOrFail();
        $this->assertSame(UserRole::Visitor, $user->role);

        $accessToken = (string) $response->json('data.access_token');
        $decoded = JWT::decode($accessToken, new Key($this->publicKeyPem(), 'RS256'));

        $this->assertSame($user->id, $decoded->sub);
        $this->assertSame('jane.visitor@example.com', $decoded->email);
        $this->assertSame(UserRole::Visitor->value, $decoded->role);
        $this->assertNull($decoded->event_id);
        $this->assertSame('xhibia-auth', $decoded->iss);
        $this->assertIsInt($decoded->iat);
        $this->assertSame($decoded->iat + 900, $decoded->exp);

        $rawRefreshToken = (string) $response->json('data.refresh_token');
        $storedRefresh = RefreshToken::query()->where('user_id', $user->id)->firstOrFail();
        $this->assertSame(hash('sha256', $rawRefreshToken), $storedRefresh->token_hash);
        $this->assertNotSame($rawRefreshToken, $storedRefresh->token_hash);
        $this->assertNull($storedRefresh->revoked_at);
    }

    public function test_register_validates_duplicate_email_and_weak_password(): void
    {
        User::factory()->create(['email' => 'taken@example.com']);

        $this->postJson('/api/v1/auth/register', [
            'name' => 'Duplicate User',
            'email' => 'TAKEN@example.com',
            'password' => 'short',
        ])
            ->assertUnprocessable()
            ->assertJsonValidationErrors(['email', 'password']);
    }
}
