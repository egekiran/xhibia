<?php

declare(strict_types=1);

namespace App\Services;

use App\Contracts\EventBusPublisher;

final class NullEventBusPublisher implements EventBusPublisher
{
    /**
     * @param  array<string, mixed>  $payload
     */
    public function publish(string $routingKey, array $payload): void
    {
        // Intentionally no-op when RabbitMQ publishing is disabled (e.g. unit/feature tests).
    }
}
