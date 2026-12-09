<?php

declare(strict_types=1);

namespace App\Services;

use App\Data\JwtPayload;
use App\Enums\UserRole;
use App\Exceptions\InvalidTokenException;
use App\Models\User;
use Firebase\JWT\JWT;
use Firebase\JWT\Key;
use Illuminate\Support\Carbon;
use RuntimeException;
use Throwable;
use ValueError;

class JwtService
{
    private const string ALGORITHM = 'RS256';

    public function issueAccessToken(User $user): string
    {
        $issuedAt = Carbon::now()->getTimestamp();
        $expiresAt = $issuedAt + $this->accessTokenTtlSeconds();

        $payload = [
            'sub' => (string) $user->id,
            'email' => $user->email,
            'role' => $user->role->value,
            'event_id' => $user->event_id,
            'iss' => $this->issuer(),
            'iat' => $issuedAt,
            'exp' => $expiresAt,
        ];

        return JWT::encode($payload, $this->loadPrivateKey(), self::ALGORITHM);
    }

    public function verifyAccessToken(string $token): JwtPayload
    {
        if (trim($token) === '') {
            throw new InvalidTokenException('Access token is empty.');
        }

        try {
            JWT::$timestamp = Carbon::now()->getTimestamp();
            $decoded = JWT::decode($token, new Key($this->getPublicKeyPem(), self::ALGORITHM));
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

    public function getPublicKeyPem(): string
    {
        return $this->loadKey('jwt.public_key', 'jwt.public_key_path', 'public');
    }

    public function issuer(): string
    {
        return (string) config('jwt.issuer', 'xhibia-auth');
    }

    public function algorithm(): string
    {
        return self::ALGORITHM;
    }

    public function accessTokenTtlSeconds(): int
    {
        return max(1, (int) config('jwt.access_ttl_minutes', 15)) * 60;
    }

    private function loadPrivateKey(): string
    {
        return $this->loadKey('jwt.private_key', 'jwt.private_key_path', 'private');
    }

    private function loadKey(string $inlineConfigKey, string $pathConfigKey, string $label): string
    {
        $inline = config($inlineConfigKey);
        if (is_string($inline) && trim($inline) !== '') {
            return str_replace('\n', "\n", trim($inline));
        }

        $configuredPath = (string) config($pathConfigKey, '');
        if ($configuredPath === '') {
            throw new RuntimeException("JWT {$label} key is not configured.");
        }

        $resolvedPath = str_starts_with($configuredPath, DIRECTORY_SEPARATOR)
            ? $configuredPath
            : base_path($configuredPath);

        if (! is_file($resolvedPath) || ! is_readable($resolvedPath)) {
            throw new RuntimeException(
                "JWT {$label} key file not found or unreadable at [{$resolvedPath}]. Run `php artisan jwt:generate-keys`."
            );
        }

        $contents = file_get_contents($resolvedPath);
        if ($contents === false || trim($contents) === '') {
            throw new RuntimeException("JWT {$label} key file at [{$resolvedPath}] is empty.");
        }

        return $contents;
    }
}
