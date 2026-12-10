<?php

declare(strict_types=1);

namespace App\Http\Controllers\Api\V1;

use App\Enums\ExhibitorStatus;
use App\Http\Controllers\Controller;
use App\Http\Resources\ExhibitorResource;
use App\Models\Exhibitor;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\AnonymousResourceCollection;

class ExternalEventController extends Controller
{
    public function exhibitors(Request $request): AnonymousResourceCollection
    {
        $eventId = (string) $request->attributes->get('current_event_id');
        $perPage = min(100, max(1, (int) $request->integer('per_page', 50)));

        $exhibitors = Exhibitor::query()
            ->where('event_id', $eventId)
            ->where('status', ExhibitorStatus::Approved)
            ->withCount(['staff', 'invitees'])
            ->orderBy('company_name')
            ->paginate($perPage);

        return ExhibitorResource::collection($exhibitors);
    }
}
