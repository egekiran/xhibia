<?php

declare(strict_types=1);

namespace App\Http\Controllers;

use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\Response;
use Throwable;

class HealthController extends Controller
{
    public function __invoke(): JsonResponse
    {
        try {
            DB::connection()->select('SELECT 1');

            return response()->json([
                'status' => 'ok',
                'service' => 'event-service',
                'database' => 'connected',
            ], Response::HTTP_OK);
        } catch (Throwable) {
            return response()->json([
                'status' => 'error',
                'service' => 'event-service',
                'database' => 'disconnected',
            ], Response::HTTP_SERVICE_UNAVAILABLE);
        }
    }
}
