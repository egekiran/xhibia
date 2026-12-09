<?php

declare(strict_types=1);

namespace App\Services;

use App\Data\JwtPayload;
use App\Enums\UserRole;
use App\Exceptions\InvalidTokenException;
use Firebase\JWT\JWT;
use Firebase\JWT\Key;
use Illuminate\Support\Carbon;
use Illuminate\Support\Facades\Cache;
use Illuminate\Support\Facades\Http;
use RuntimeException;
use Throwable;
use ValueError;

class JwtVerifierService
{
    private const string ALGORITHM = 'RS256';

    private const string CACHE_KEY = 'xhibia:jwt:public_key_pem';

    public function verify(string $token): JwtPayload
    {
        if (trim($token) === '') {
            throw new InvalidTokenException('Access token is empty.');
        }

        $publicKeyPem = $this->resolvePublicKeyPem();

        try {
            JWT::$timestamp = Carbon::now()->getTimestamp();
            $decoded = JWT::decode($token, new Key($publicKeyPem, self::ALGORITHM));
        } catch (Throwable $e) {
            throw new InvalidTokenException('Invalid or expired access token.', previous: $e);
        } finally {
            JWT::$timestamp = null;
        }

        if (
            ! isset($decoded->sub, $decoded->email, $decoded->role, $decoded->iss, $decoded->iat, $decoded->exp)
            || ! is_string($decoded->sub)
            || ! is_string($decoded->email)
            || ! is_string($decoded->role)
            || ! is_string($decoded->iss)
            || ! is_int($decoded->iat)
            || ! is_int($decoded->exp)
        ) {
            throw new InvalidTokenException('Access token is missing required claims.');
        }

        if ($decoded->iss !== $this->issuer()) {
            throw new InvalidTokenException('Access token issuer is invalid.');
        }

        $eventId = $decoded->event_id ?? null;
        if ($eventId !== null && ! is_string($eventId)) {
            throw new InvalidTokenException('Access token event_id claim is invalid.');
        }

        try {
            $role = UserRole::from($decoded->role);
        } catch (ValueError $e) {
            throw new InvalidTokenException('Access token role claim is invalid.', previous: $e);
        }

        return new JwtPayload(
            sub: $decoded->sub,
            email: $decoded->email,
            role: $role,
            eventId: $eventId,
            iss: $decoded->iss,
            iat: $decoded->iat,
            exp: $decoded->exp,
        );
    }

    public function resolvePublicKeyPem(): string
    {
        $inline = config('jwt.public_key');
        if (is_string($inline) && trim($inline) !== '') {
            return str_replace('\n', "\n", trim($inline));
        }

        $ttl = max(60, (int) config('jwt.public_key_cache_ttl', 3600));

        /** @var string $pem */
        $pem = Cache::remember(self::CACHE_KEY, $ttl, fn (): string => $this->fetchPublicKeyFromAuthService());

        return $pem;
    }

    public function forgetCachedPublicKey(): void
    {
        Cache::forget(self::CACHE_KEY);
    }

    private function fetchPublicKeyFromAuthService(): string
    {
        $url = (string) config('jwt.public_key_url', '');
        if ($url === '') {
            throw new RuntimeException('AUTH_SERVICE_PUBLIC_KEY_URL is not configured.');
        }

        $timeout = max(1, (int) config('jwt.http_timeout_seconds', 5));

        $response = Http::timeout($timeout)
            ->acceptJson()
            ->get($url);

        if (! $response->successful()) {
            throw new RuntimeException(
                "Failed to fetch RSA public key from auth-service (HTTP {$response->status()})."
            );
        }

        $publicKey = $response->json('public_key');
        if (! is_string($publicKey) || trim($publicKey) === '') {
            throw new RuntimeException('Auth service response did not contain a valid public_key PEM.');
        }

        return trim($publicKey);
    }

    private function issuer(): string
    {
        return (string) config('jwt.issuer', 'xhibia-auth');
    }
}
