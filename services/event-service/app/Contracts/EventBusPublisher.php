<?php

declare(strict_types=1);

namespace App\Contracts;

interface EventBusPublisher
{
    /**
     * Publish a domain event payload to the configured topic exchange.
     *
     * @param  array<string, mixed>  $payload
     */
    public function publish(string $routingKey, array $payload): void;
}
