<?php

declare(strict_types=1);

namespace Tests\Feature\Auth;

use App\Enums\UserRole;
use App\Models\User;
use App\Services\JwtService;
use Illuminate\Support\Facades\Hash;

class ProvisionExhibitorTest extends AuthTestCase
{
    public function test_organizer_can_provision_new_exhibitor_with_temporary_password_and_login_works(): void
    {
        $organizer = User::factory()->withRole(UserRole::Organizer)->create();
        $token = app(JwtService::class)->issueAccessToken($organizer);

        $response = $this->withToken($token)->postJson('/api/v1/auth/provision-exhibitor', [
            'name' => 'Nova Robotics Ltd',
            'email' => 'Booth@NovaRobotics.io',
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.email', 'booth@novarobotics.io')
            ->assertJsonPath('data.created', true);

        $tempPassword = (string) $response->json('data.temporary_password');
        $this->assertSame(12, strlen($tempPassword));

        $user = User::query()->where('email', 'booth@novarobotics.io')->first();
        $this->assertNotNull($user);
        $this->assertSame(UserRole::Exhibitor, $user->role);
        $this->assertTrue(Hash::check($tempPassword, $user->password));

        // Provisioned exhibitor can immediately authenticate with their temporary password.
        $this->postJson('/api/v1/auth/login', [
            'email' => 'booth@novarobotics.io',
            'password' => $tempPassword,
        ])->assertOk();
    }

    public function test_existing_user_is_returned_idempotently_without_overwriting_password_or_role(): void
    {
        $admin = User::factory()->withRole(UserRole::SuperAdmin)->create();
        $token = app(JwtService::class)->issueAccessToken($admin);

        $existingOrganizer = User::factory()->withRole(UserRole::Organizer)->create([
            'email' => 'existing-org@xhibia.test',
            'password' => 'KeepMyPassword123!',
        ]);

        $response = $this->withToken($token)->postJson('/api/v1/auth/provision-exhibitor', [
            'name' => 'Some Company',
            'email' => 'EXISTING-ORG@xhibia.test',
        ]);

        $response
            ->assertOk()
            ->assertJsonPath('data.user_id', $existingOrganizer->id)
            ->assertJsonPath('data.email', 'existing-org@xhibia.test')
            ->assertJsonPath('data.created', false)
            ->assertJsonMissingPath('data.temporary_password');

        $existingOrganizer->refresh();
        $this->assertSame(UserRole::Organizer, $existingOrganizer->role);
        $this->assertTrue(Hash::check('KeepMyPassword123!', $existingOrganizer->password));
    }

    public function test_visitor_and_exhibitor_roles_are_forbidden_from_provisioning(): void
    {
        $jwt = app(JwtService::class);

        $visitor = User::factory()->withRole(UserRole::Visitor)->create();
        $this->withToken($jwt->issueAccessToken($visitor))
            ->postJson('/api/v1/auth/provision-exhibitor', [
                'name' => 'Blocked Corp',
                'email' => 'blocked1@xhibia.test',
            ])
            ->assertForbidden();

        $exhibitor = User::factory()->withRole(UserRole::Exhibitor)->create();
        $this->withToken($jwt->issueAccessToken($exhibitor))
            ->postJson('/api/v1/auth/provision-exhibitor', [
                'name' => 'Blocked Corp 2',
                'email' => 'blocked2@xhibia.test',
            ])
            ->assertForbidden();
    }
}
