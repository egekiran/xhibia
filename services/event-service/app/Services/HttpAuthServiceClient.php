<?php

declare(strict_types=1);

namespace App\Services;

use App\Contracts\AuthServiceClient;
use App\DTOs\ProvisionedExhibitorAccount;
use Illuminate\Support\Facades\Http;
use RuntimeException;

final readonly class HttpAuthServiceClient implements AuthServiceClient
{
    public function __construct(
        private string $baseUrl,
        private float $timeoutSeconds = 5.0,
    ) {}

    public function provisionExhibitor(
        string $name,
        string $email,
        string $bearerToken,
    ): ProvisionedExhibitorAccount {
        $url = rtrim($this->baseUrl, '/').'/api/v1/auth/provision-exhibitor';

        $response = Http::withToken($bearerToken)
            ->acceptJson()
            ->asJson()
            ->timeout($this->timeoutSeconds)
            ->post($url, [
                'name' => $name,
                'email' => $email,
            ]);

        if (! $response->successful()) {
            $message = (string) ($response->json('message') ?? 'Auth service provisioning failed.');
            throw new RuntimeException("Auth service error ({$response->status()}): {$message}");
        }

        $body = $response->json('data') ?? $response->json();
        if (! is_array($body) || ! is_string($body['user_id'] ?? null) || ! is_string($body['email'] ?? null)) {
            throw new RuntimeException('Auth service returned an invalid provisioning response.');
        }

        $created = (bool) ($body['created'] ?? false);
        $tempPassword = is_string($body['temporary_password'] ?? null)
            ? $body['temporary_password']
            : null;

        return new ProvisionedExhibitorAccount(
            userId: $body['user_id'],
            email: $body['email'],
            created: $created,
            temporaryPassword: $created ? $tempPassword : null,
        );
    }
}
