<?php

declare(strict_types=1);

namespace App\DTOs;

final readonly class ProvisionedExhibitorAccount
{
    public function __construct(
        public string $userId,
        public string $email,
        public bool $created,
        public ?string $temporaryPassword = null,
    ) {}
}
