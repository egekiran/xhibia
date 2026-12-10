<?php

declare(strict_types=1);

namespace App\Providers;

use App\Contracts\AuthServiceClient;
use App\Contracts\EventBusPublisher;
use App\Services\HttpAuthServiceClient;
use App\Services\MongoCatalogClient;
use App\Services\NullEventBusPublisher;
use App\Services\RabbitMqEventBusPublisher;
use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(MongoCatalogClient::class);

        $this->app->singleton(AuthServiceClient::class, function (): AuthServiceClient {
            return new HttpAuthServiceClient(
                baseUrl: (string) config('services.auth_service.url', 'http://auth-service:8001'),
                timeoutSeconds: (float) config('services.auth_service.timeout', 5.0),
            );
        });

        $this->app->singleton(EventBusPublisher::class, function (): EventBusPublisher {
            if (! (bool) config('rabbitmq.enabled', true)) {
                return new NullEventBusPublisher;
            }

            return new RabbitMqEventBusPublisher(
                host: (string) config('rabbitmq.host', 'rabbitmq'),
                port: (int) config('rabbitmq.port', 5672),
                user: (string) config('rabbitmq.user', 'xhibia'),
                password: (string) config('rabbitmq.password', ''),
                vhost: (string) config('rabbitmq.vhost', '/'),
                exchange: (string) config('rabbitmq.exchange', 'xhibia.events'),
                timeout: (float) config('rabbitmq.timeout', 5.0),
            );
        });
    }

    public function boot(): void
    {
        //
    }
}
