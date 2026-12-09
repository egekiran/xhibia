<?php

declare(strict_types=1);

namespace Tests\Feature\Auth;

use App\Enums\UserRole;
use App\Models\User;
use App\Services\JwtService;
use Database\Seeders\DatabaseSeeder;
use Firebase\JWT\JWT;
use Firebase\JWT\Key;
use Illuminate\Support\Facades\File;

class PublicKeyAndHealthTest extends AuthTestCase
{
    public function test_public_key_endpoint_returns_pem_that_verifies_issued_jwts(): void
    {
        $user = User::factory()->create();
        $accessToken = app(JwtService::class)->issueAccessToken($user);

        $response = $this->getJson('/api/v1/auth/public-key');

        $response
            ->assertOk()
            ->assertJsonPath('algorithm', 'RS256')
            ->assertJsonPath('issuer', 'xhibia-auth');

        $publicKeyPem = (string) $response->json('public_key');
        $this->assertStringContainsString('-----BEGIN PUBLIC KEY-----', $publicKeyPem);
        $this->assertStringContainsString('-----END PUBLIC KEY-----', $publicKeyPem);

        $decoded = JWT::decode($accessToken, new Key($publicKeyPem, 'RS256'));
        $this->assertSame($user->id, $decoded->sub);
        $this->assertSame($user->email, $decoded->email);
    }

    public function test_health_endpoint_checks_database_and_returns_ok(): void
    {
        $this->getJson('/health')
            ->assertOk()
            ->assertExactJson([
                'status' => 'ok',
                'service' => 'auth-service',
                'database' => 'connected',
            ]);
    }

    public function test_jwt_generate_keys_command_creates_2048_bit_rsa_keypair(): void
    {
        $tempDir = storage_path('framework/testing/jwt-keys-'.uniqid());
        $privatePath = $tempDir.'/private.pem';
        $publicPath = $tempDir.'/public.pem';

        config()->set('jwt.private_key', null);
        config()->set('jwt.public_key', null);
        config()->set('jwt.private_key_path', $privatePath);
        config()->set('jwt.public_key_path', $publicPath);

        try {
            $this->artisan('jwt:generate-keys')
                ->assertSuccessful();

            $this->assertFileExists($privatePath);
            $this->assertFileExists($publicPath);

            $key = openssl_pkey_get_private((string) file_get_contents($privatePath));
            $this->assertNotFalse($key);

            $details = openssl_pkey_get_details($key);
            $this->assertIsArray($details);
            $this->assertSame(2048, $details['bits']);
            $this->assertSame(OPENSSL_KEYTYPE_RSA, $details['type']);
        } finally {
            File::deleteDirectory($tempDir);
        }
    }

    public function test_database_seeder_creates_super_admin_idempotently(): void
    {
        $this->seed(DatabaseSeeder::class);
        $this->seed(DatabaseSeeder::class);

        $this->assertDatabaseCount('users', 1);

        $admin = User::query()->where('email', 'superadmin@xhibia.test')->firstOrFail();
        $this->assertSame(UserRole::SuperAdmin, $admin->role);
        $this->assertNull($admin->event_id);
        $this->assertTrue($admin->is_active);
    }
}
