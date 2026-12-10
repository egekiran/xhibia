<?php

declare(strict_types=1);

namespace App\Contracts;

use App\DTOs\ProvisionedExhibitorAccount;

interface AuthServiceClient
{
    public function provisionExhibitor(
        string $name,
        string $email,
        string $bearerToken,
    ): ProvisionedExhibitorAccount;
}
