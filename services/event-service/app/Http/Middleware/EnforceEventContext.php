<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Enums\EventStatus;
use App\Models\Event;
use App\Services\EventContextService;
use Closure;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final readonly class EnforceEventContext
{
    public function __construct(
        private EventContextService $eventContext,
    ) {}

    /**
     * @param  Closure(Request): Response  $next
     */
    public function handle(Request $request, Closure $next): Response
    {
        $eventId = $this->resolveEventId($request);
        $request->attributes->set('current_event_id', $eventId);

        return $this->eventContext->runInScope($eventId, static fn (): Response => $next($request));
    }

    private function resolveEventId(Request $request): string
    {
        $existingEventId = $request->attributes->get('current_event_id');
        if (is_string($existingEventId) && Str::isUuid($existingEventId)) {
            return $existingEventId;
        }

        $jwtEventId = $request->attributes->get('auth_event_id');
        $jwtEventId = is_string($jwtEventId) && $jwtEventId !== '' ? $jwtEventId : null;

        $eventParam = $request->route('event');
        if ($eventParam instanceof Event) {
            $this->assertMatchesJwtScope($eventParam->id, $jwtEventId);

            return $eventParam->id;
        }

        if (is_string($eventParam)) {
            if (! Str::isUuid($eventParam)) {
                throw new NotFoundHttpException('Event not found.');
            }

            $this->assertMatchesJwtScope($eventParam, $jwtEventId);

            return $eventParam;
        }

        $slugParam = $request->route('slug');
        if (is_string($slugParam) && $slugParam !== '') {
            $event = Event::query()
                ->where('slug', $slugParam)
                ->where('status', EventStatus::Published)
                ->first();

            if ($event === null) {
                throw new NotFoundHttpException('Event not found.');
            }

            $request->attributes->set('current_event', $event);

            return $event->id;
        }

        $exhibitorParam = $request->route('exhibitor');
        if (is_string($exhibitorParam)) {
            if (! Str::isUuid($exhibitorParam)) {
                throw new NotFoundHttpException('Exhibitor not found.');
            }

            if ($jwtEventId !== null) {
                return $jwtEventId;
            }

            $eventId = DB::table('exhibitors')
                ->where('id', $exhibitorParam)
                ->value('event_id');

            if (! is_string($eventId) || ! Str::isUuid($eventId)) {
                throw new NotFoundHttpException('Exhibitor not found.');
            }

            return $eventId;
        }

        if ($jwtEventId !== null && Str::isUuid($jwtEventId)) {
            return $jwtEventId;
        }

        throw new AccessDeniedHttpException('Event context could not be resolved.');
    }

    private function assertMatchesJwtScope(string $targetEventId, ?string $jwtEventId): void
    {
        if ($jwtEventId !== null && $jwtEventId !== $targetEventId) {
            throw new AccessDeniedHttpException('Forbidden: token event scope does not match requested event.');
        }
    }
}
