<?php

declare(strict_types=1);

namespace Tests\Feature\Auth;

use Illuminate\Foundation\Testing\RefreshDatabase;
use RuntimeException;
use Tests\TestCase;

abstract class AuthTestCase extends TestCase
{
    use RefreshDatabase;

    private static ?string $testPrivateKey = null;

    private static ?string $testPublicKey = null;

    protected function setUp(): void
    {
        parent::setUp();

        if (self::$testPrivateKey === null || self::$testPublicKey === null) {
            [$privateKey, $publicKey] = self::generateRsaKeyPair();
            self::$testPrivateKey = $privateKey;
            self::$testPublicKey = $publicKey;
        }

        config()->set('jwt.private_key', self::$testPrivateKey);
        config()->set('jwt.public_key', self::$testPublicKey);
        config()->set('jwt.issuer', 'xhibia-auth');
        config()->set('jwt.access_ttl_minutes', 15);
        config()->set('jwt.refresh_ttl_days', 30);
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
        return self::$testPublicKey ?? '';
    }
}
