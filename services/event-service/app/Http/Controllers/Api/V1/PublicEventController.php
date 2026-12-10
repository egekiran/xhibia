<?php

declare(strict_types=1);

namespace App\Http\Controllers\Api\V1;

use App\Enums\EventStatus;
use App\Enums\ExhibitorStatus;
use App\Http\Controllers\Controller;
use App\Http\Resources\EventResource;
use App\Http\Resources\ExhibitorResource;
use App\Models\Event;
use App\Models\Exhibitor;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\AnonymousResourceCollection;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

class PublicEventController extends Controller
{
    public function index(Request $request): AnonymousResourceCollection
    {
        $perPage = min(50, max(1, (int) $request->integer('per_page', 15)));

        $events = Event::query()
            ->where('status', EventStatus::Published)
            ->orderBy('starts_at')
            ->paginate($perPage);

        return EventResource::collection($events);
    }

    public function show(string $slug): EventResource
    {
        $event = Event::query()
            ->where('slug', $slug)
            ->where('status', EventStatus::Published)
            ->first();

        if ($event === null) {
            throw new NotFoundHttpException('Event not found.');
        }

        return new EventResource($event);
    }

    public function exhibitors(Request $request): AnonymousResourceCollection
    {
        $eventId = (string) $request->attributes->get('current_event_id');
        $perPage = min(100, max(1, (int) $request->integer('per_page', 25)));

        $exhibitors = Exhibitor::query()
            ->where('event_id', $eventId)
            ->where('status', ExhibitorStatus::Approved)
            ->withCount(['staff', 'invitees'])
            ->orderBy('company_name')
            ->paginate($perPage);

        return ExhibitorResource::collection($exhibitors);
    }
}
