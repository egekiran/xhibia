<?php

declare(strict_types=1);

namespace App\Services;

use App\Contracts\EventBusPublisher;
use PhpAmqpLib\Channel\AMQPChannel;
use PhpAmqpLib\Connection\AMQPStreamConnection;
use PhpAmqpLib\Message\AMQPMessage;
use RuntimeException;
use Throwable;

final class RabbitMqEventBusPublisher implements EventBusPublisher
{
    private ?AMQPStreamConnection $connection = null;

    private ?AMQPChannel $channel = null;

    public function __construct(
        private readonly string $host,
        private readonly int $port,
        private readonly string $user,
        private readonly string $password,
        private readonly string $vhost,
        private readonly string $exchange,
        private readonly float $timeout = 5.0,
    ) {}

    /**
     * @param  array<string, mixed>  $payload
     */
    public function publish(string $routingKey, array $payload): void
    {
        $encoded = json_encode($payload, JSON_THROW_ON_ERROR);

        $message = new AMQPMessage($encoded, [
            'content_type' => 'application/json',
            'delivery_mode' => AMQPMessage::DELIVERY_MODE_PERSISTENT,
            'timestamp' => time(),
        ]);

        try {
            $channel = $this->channel();
            $channel->basic_publish($message, $this->exchange, $routingKey);
        } catch (Throwable $firstError) {
            // Reconnect once in case an idle FrankenPHP worker socket dropped.
            $this->disconnect();
            try {
                $channel = $this->channel();
                $channel->basic_publish($message, $this->exchange, $routingKey);
            } catch (Throwable $retryError) {
                throw new RuntimeException(
                    "Failed to publish RabbitMQ event [{$routingKey}]: {$retryError->getMessage()}",
                    previous: $firstError,
                );
            }
        }
    }

    private function channel(): AMQPChannel
    {
        if ($this->connection !== null && $this->connection->isConnected() && $this->channel !== null && $this->channel->is_open()) {
            return $this->channel;
        }

        $this->disconnect();

        $this->connection = new AMQPStreamConnection(
            host: $this->host,
            port: $this->port,
            user: $this->user,
            password: $this->password,
            vhost: $this->vhost,
            insist: false,
            login_method: 'AMQPLAIN',
            login_response: null,
            locale: 'en_US',
            connection_timeout: $this->timeout,
            read_write_timeout: $this->timeout,
        );

        $this->channel = $this->connection->channel();
        $this->channel->exchange_declare(
            exchange: $this->exchange,
            type: 'topic',
            passive: false,
            durable: true,
            auto_delete: false,
        );

        return $this->channel;
    }

    public function disconnect(): void
    {
        try {
            if ($this->channel !== null && $this->channel->is_open()) {
                $this->channel->close();
            }
        } catch (Throwable) {
            // Ignore cleanup errors on broken sockets.
        }

        try {
            if ($this->connection !== null && $this->connection->isConnected()) {
                $this->connection->close();
            }
        } catch (Throwable) {
            // Ignore cleanup errors on broken sockets.
        }

        $this->channel = null;
        $this->connection = null;
    }

    public function __destruct()
    {
        $this->disconnect();
    }
}
