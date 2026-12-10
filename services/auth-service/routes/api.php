<?php

declare(strict_types=1);

use App\Http\Controllers\Api\V1\AuthController;
use Illuminate\Support\Facades\Route;

Route::prefix('v1/auth')->group(function (): void {
    Route::post('/register', [AuthController::class, 'register']);
    Route::post('/login', [AuthController::class, 'login']);
    Route::post('/refresh', [AuthController::class, 'refresh']);
    Route::post('/logout', [AuthController::class, 'logout']);
    Route::get('/public-key', [AuthController::class, 'publicKey']);

    Route::middleware('jwt.auth')->group(function (): void {
        Route::get('/me', [AuthController::class, 'me']);

        Route::post('/provision-exhibitor', [AuthController::class, 'provisionExhibitor'])
            ->middleware('role:super_admin,organizer');
    });
});
