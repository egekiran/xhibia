<?php

declare(strict_types=1);

namespace Tests\Feature\Auth;

use App\Enums\UserRole;
use App\Models\User;
use Firebase\JWT\JWT;
use Firebase\JWT\Key;
use Illuminate\Support\Str;

class LoginTest extends AuthTestCase
{
    public function test_login_returns_tokens_with_scoped_role_and_event_id_claims(): void
    {
        $eventId = Str::uuid()->toString();

        $user = User::factory()
            ->withRole(UserRole::Organizer, $eventId)
            ->create([
                'email' => 'organizer@example.com',
                'password' => 'OrganizerPass123!',
            ]);

        $response = $this->postJson('/api/v1/auth/login', [
            'email' => 'ORGANIZER@example.com',
            'password' => 'OrganizerPass123!',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.token_type', 'Bearer')
            ->assertJsonPath('data.user.id', $user->id)
            ->assertJsonPath('data.user.role', UserRole::Organizer->value)
            ->assertJsonPath('data.user.event_id', $eventId);

        $decoded = JWT::decode(
            (string) $response->json('data.access_token'),
            new Key($this->publicKeyPem(), 'RS256'),
        );

        $this->assertSame($user->id, $decoded->sub);
        $this->assertSame(UserRole::Organizer->value, $decoded->role);
        $this->assertSame($eventId, $decoded->event_id);
        $this->assertSame('xhibia-auth', $decoded->iss);
    }

    public function test_login_rejects_invalid_credentials(): void
    {
        User::factory()->create([
            'email' => 'user@example.com',
            'password' => 'CorrectPass123!',
        ]);

        $this->postJson('/api/v1/auth/login', [
            'email' => 'user@example.com',
            'password' => 'WrongPass123!',
        ])->assertUnauthorized();

        $this->postJson('/api/v1/auth/login', [
            'email' => 'unknown@example.com',
            'password' => 'CorrectPass123!',
        ])->assertUnauthorized();
    }

    public function test_login_rejects_inactive_user(): void
    {
        User::factory()
            ->inactive()
            ->create([
                'email' => 'disabled@example.com',
                'password' => 'ValidPass123!',
            ]);

        $this->postJson('/api/v1/auth/login', [
            'email' => 'disabled@example.com',
            'password' => 'ValidPass123!',
        ])->assertUnauthorized();
    }
}
