<?php

declare(strict_types=1);

use App\Http\Controllers\Api\V1\EventController;
use App\Http\Controllers\Api\V1\ExhibitorController;
use App\Http\Controllers\Api\V1\ExternalEventController;
use App\Http\Controllers\Api\V1\ProductController;
use App\Http\Controllers\Api\V1\PublicEventController;
use Illuminate\Support\Facades\Route;

Route::prefix('v1')->group(function (): void {
    // Headless External API (X-Event-API-Key) — registered before {slug} routes
    Route::middleware(['event.api_key', 'event.context'])->group(function (): void {
        Route::get('/events/external/exhibitors', [ExternalEventController::class, 'exhibitors']);
        Route::get('/events/external/products', [ProductController::class, 'externalIndex']);
    });

    // Public / Portal Routes (No Auth required)
    Route::get('/events', [PublicEventController::class, 'index']);
    Route::get('/events/{slug}', [PublicEventController::class, 'show']);
    Route::get('/events/{slug}/exhibitors', [PublicEventController::class, 'exhibitors'])
        ->middleware('event.context');
    Route::get('/events/{slug}/products', [ProductController::class, 'publicIndex'])
        ->middleware('event.context');

    // Protected Management Routes (Stateless RS256 JWT + RBAC)
    Route::middleware('jwt.auth')->group(function (): void {
        Route::post('/events', [EventController::class, 'store'])
            ->middleware('role:super_admin');

        Route::patch('/events/{event}', [EventController::class, 'update'])
            ->whereUuid('event')
            ->middleware('role:super_admin,organizer');

        Route::post('/events/{event}/api-keys', [EventController::class, 'createApiKey'])
            ->whereUuid('event')
            ->middleware('role:super_admin,organizer');

        Route::post('/events/{event}/exhibitors', [ExhibitorController::class, 'store'])
            ->whereUuid('event')
            ->middleware(['role:super_admin,organizer', 'event.context']);

        Route::post('/events/{event}/exhibitors/import', [ExhibitorController::class, 'importCsv'])
            ->whereUuid('event')
            ->middleware(['role:super_admin,organizer', 'event.context']);

        Route::patch('/exhibitors/{exhibitor}/quotas', [ExhibitorController::class, 'updateQuotas'])
            ->whereUuid('exhibitor')
            ->middleware(['role:super_admin,organizer', 'event.context']);

        Route::get('/exhibitors/{exhibitor}/staff', [ExhibitorController::class, 'listStaff'])
            ->whereUuid('exhibitor')
            ->middleware(['role:super_admin,organizer,exhibitor', 'event.context']);

        Route::post('/exhibitors/{exhibitor}/staff', [ExhibitorController::class, 'addStaff'])
            ->whereUuid('exhibitor')
            ->middleware(['role:super_admin,organizer,exhibitor', 'event.context']);

        Route::get('/exhibitors/{exhibitor}/invitees', [ExhibitorController::class, 'listInvitees'])
            ->whereUuid('exhibitor')
            ->middleware(['role:super_admin,organizer,exhibitor', 'event.context']);

        Route::post('/exhibitors/{exhibitor}/invitees', [ExhibitorController::class, 'addInvitee'])
            ->whereUuid('exhibitor')
            ->middleware(['role:super_admin,organizer,exhibitor', 'event.context']);

        Route::post('/exhibitors/{exhibitor}/products', [ProductController::class, 'store'])
            ->whereUuid('exhibitor')
            ->middleware(['role:super_admin,organizer,exhibitor', 'event.context']);

        Route::patch('/exhibitors/{exhibitor}/products/{productId}', [ProductController::class, 'update'])
            ->whereUuid('exhibitor')
            ->whereUuid('productId')
            ->middleware(['role:super_admin,organizer,exhibitor', 'event.context']);

        Route::delete('/exhibitors/{exhibitor}/products/{productId}', [ProductController::class, 'destroy'])
            ->whereUuid('exhibitor')
            ->whereUuid('productId')
            ->middleware(['role:super_admin,organizer,exhibitor', 'event.context']);
    });
});
