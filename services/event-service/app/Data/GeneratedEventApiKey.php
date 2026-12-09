<?php

declare(strict_types=1);

namespace App\Data;

use App\Models\EventApiKey;

final readonly class GeneratedEventApiKey
{
    public function __construct(
        public EventApiKey $apiKey,
        public string $plainTextKey,
    ) {}
}
