<?php

declare(strict_types=1);

use App\Exceptions\DomainConflictException;
use App\Http\Controllers\HealthController;
use App\Http\Middleware\AuthenticateEventApiKey;
use App\Http\Middleware\EnforceEventContext;
use App\Http\Middleware\JwtAuthenticate;
use App\Http\Middleware\RequireRole;
use Illuminate\Foundation\Application;
use Illuminate\Foundation\Configuration\Exceptions;
use Illuminate\Foundation\Configuration\Middleware;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\Route;
use Symfony\Component\HttpFoundation\Response;

return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(
        api: __DIR__.'/../routes/api.php',
        commands: __DIR__.'/../routes/console.php',
        then: function (): void {
            Route::get('/health', HealthController::class);
        },
    )
    ->withMiddleware(function (Middleware $middleware): void {
        $middleware->alias([
            'jwt.auth' => JwtAuthenticate::class,
            'role' => RequireRole::class,
            'event.api_key' => AuthenticateEventApiKey::class,
            'event.context' => EnforceEventContext::class,
        ]);
    })
    ->withExceptions(function (Exceptions $exceptions): void {
        $exceptions->shouldRenderJsonWhen(static fn (): bool => true);
        $exceptions->render(static function (DomainConflictException $e): JsonResponse {
            return response()->json([
                'error' => $e->errorCode(),
                'message' => $e->getMessage(),
            ], Response::HTTP_CONFLICT);
        });
    })->create();
