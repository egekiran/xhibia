<?php

declare(strict_types=1);

namespace App\Http\Controllers\Api\V1;

use App\Actions\Events\CreateEventAction;
use App\Actions\Events\GenerateEventApiKeyAction;
use App\Actions\Events\UpdateEventAction;
use App\Enums\UserRole;
use App\Http\Controllers\Controller;
use App\Http\Requests\Events\CreateEventRequest;
use App\Http\Requests\Events\GenerateEventApiKeyRequest;
use App\Http\Requests\Events\UpdateEventRequest;
use App\Http\Resources\EventApiKeyCreatedResource;
use App\Http\Resources\EventResource;
use App\Models\Event;
use Illuminate\Http\JsonResponse;
use Symfony\Component\HttpFoundation\Response;

class EventController extends Controller
{
    public function store(CreateEventRequest $request, CreateEventAction $action): JsonResponse
    {
        $event = $action->execute($request->validated());

        return (new EventResource($event))
            ->response()
            ->setStatusCode(Response::HTTP_CREATED);
    }

    public function update(UpdateEventRequest $request, Event $event, UpdateEventAction $action): EventResource
    {
        $updated = $action->execute(
            event: $event,
            data: $request->validated(),
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return new EventResource($updated);
    }

    public function createApiKey(
        GenerateEventApiKeyRequest $request,
        Event $event,
        GenerateEventApiKeyAction $action,
    ): JsonResponse {
        $generated = $action->execute(
            event: $event,
            name: $request->string('name')->toString(),
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return (new EventApiKeyCreatedResource($generated))
            ->response()
            ->setStatusCode(Response::HTTP_CREATED);
    }

    private function nullableString(mixed $value): ?string
    {
        return is_string($value) && $value !== '' ? $value : null;
    }
}
