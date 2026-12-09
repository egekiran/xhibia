<?php

declare(strict_types=1);

namespace App\Http\Controllers;

use App\Services\MongoCatalogClient;
use Illuminate\Http\JsonResponse;
use Illuminate\Support\Facades\DB;
use Symfony\Component\HttpFoundation\Response;
use Throwable;

class HealthController extends Controller
{
    public function __invoke(MongoCatalogClient $mongoCatalog): JsonResponse
    {
        $postgresOk = true;
        try {
            DB::connection()->select('SELECT 1');
        } catch (Throwable) {
            $postgresOk = false;
        }

        $mongodbOk = $mongoCatalog->ping();
        $healthy = $postgresOk && $mongodbOk;

        return response()->json([
            'status' => $healthy ? 'ok' : 'error',
            'service' => 'event-service',
            'dependencies' => [
                'postgres' => $postgresOk ? 'connected' : 'disconnected',
                'mongodb' => $mongodbOk ? 'connected' : 'disconnected',
            ],
        ], $healthy ? Response::HTTP_OK : Response::HTTP_SERVICE_UNAVAILABLE);
    }
}
