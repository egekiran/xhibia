<?php

declare(strict_types=1);

namespace Tests\Feature;

use App\Enums\UserRole;
use Firebase\JWT\JWT;
use Illuminate\Foundation\Testing\RefreshDatabase;
use Illuminate\Support\Carbon;
use Illuminate\Support\Str;
use RuntimeException;
use Tests\TestCase;

abstract class EventTestCase extends TestCase
{
    use RefreshDatabase;

    private static ?string $privateKey = null;

    private static ?string $publicKey = null;

    protected function setUp(): void
    {
        parent::setUp();

        if (self::$privateKey === null || self::$publicKey === null) {
            [$privateKey, $publicKey] = self::generateRsaKeyPair();
            self::$privateKey = $privateKey;
            self::$publicKey = $publicKey;
        }

        config()->set('jwt.public_key', self::$publicKey);
        config()->set('jwt.issuer', 'xhibia-auth');
    }

    /**
     * @return array{0: string, 1: string}
     */
    protected static function generateRsaKeyPair(): array
    {
        $resource = openssl_pkey_new([
            'private_key_bits' => 2048,
            'private_key_type' => OPENSSL_KEYTYPE_RSA,
        ]);

        if ($resource === false) {
            throw new RuntimeException('Failed to generate RSA keypair for tests.');
        }

        $privateKey = '';
        openssl_pkey_export($resource, $privateKey);
        $details = openssl_pkey_get_details($resource);

        if (! is_array($details) || ! is_string($details['key'] ?? null)) {
            throw new RuntimeException('Failed to extract RSA public key for tests.');
        }

        return [$privateKey, $details['key']];
    }

    protected function publicKeyPem(): string
    {
        return self::$publicKey ?? '';
    }

    protected function issueJwt(
        UserRole $role,
        ?string $userId = null,
        ?string $eventId = null,
        int $ttlSeconds = 900,
        ?string $privateKeyOverride = null,
        string $issuer = 'xhibia-auth',
    ): string {
        $now = Carbon::now()->getTimestamp();

        return JWT::encode([
            'sub' => $userId ?? Str::uuid()->toString(),
            'email' => $role->value.'@xhibia.test',
            'role' => $role->value,
            'event_id' => $eventId,
            'iss' => $issuer,
            'iat' => $now,
            'exp' => $now + $ttlSeconds,
        ], $privateKeyOverride ?? (self::$privateKey ?? ''), 'RS256');
    }
}
