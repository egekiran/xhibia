<?php

declare(strict_types=1);

namespace App\Providers;

use App\Services\MongoCatalogClient;
use Illuminate\Support\ServiceProvider;

class AppServiceProvider extends ServiceProvider
{
    public function register(): void
    {
        $this->app->singleton(MongoCatalogClient::class);
    }

    public function boot(): void
    {
        //
    }
}
