<?php

declare(strict_types=1);

namespace App\Data;

use App\Enums\UserRole;

final readonly class JwtPayload
{
    public function __construct(
        public string $sub,
        public string $email,
        public UserRole $role,
        public ?string $eventId,
        public string $iss,
        public int $iat,
        public int $exp,
    ) {}
}
