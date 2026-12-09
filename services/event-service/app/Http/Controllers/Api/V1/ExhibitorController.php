<?php

declare(strict_types=1);

namespace App\Http\Controllers\Api\V1;

use App\Actions\Exhibitors\AddExhibitorInviteeAction;
use App\Actions\Exhibitors\AddExhibitorStaffAction;
use App\Actions\Exhibitors\CreateExhibitorAction;
use App\Enums\UserRole;
use App\Http\Controllers\Controller;
use App\Http\Requests\Exhibitors\AddExhibitorInviteeRequest;
use App\Http\Requests\Exhibitors\AddExhibitorStaffRequest;
use App\Http\Requests\Exhibitors\CreateExhibitorRequest;
use App\Http\Resources\ExhibitorInviteeResource;
use App\Http\Resources\ExhibitorResource;
use App\Http\Resources\ExhibitorStaffResource;
use App\Models\Event;
use Illuminate\Http\JsonResponse;
use Symfony\Component\HttpFoundation\Response;

class ExhibitorController extends Controller
{
    public function store(
        CreateExhibitorRequest $request,
        Event $event,
        CreateExhibitorAction $action,
    ): JsonResponse {
        $exhibitor = $action->execute(
            event: $event,
            data: $request->validated(),
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return (new ExhibitorResource($exhibitor))
            ->response()
            ->setStatusCode(Response::HTTP_CREATED);
    }

    public function addStaff(
        AddExhibitorStaffRequest $request,
        string $exhibitor,
        AddExhibitorStaffAction $action,
    ): JsonResponse {
        $staff = $action->execute(
            exhibitorId: $exhibitor,
            data: $request->validated(),
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return (new ExhibitorStaffResource($staff))
            ->response()
            ->setStatusCode(Response::HTTP_CREATED);
    }

    public function addInvitee(
        AddExhibitorInviteeRequest $request,
        string $exhibitor,
        AddExhibitorInviteeAction $action,
    ): JsonResponse {
        $invitee = $action->execute(
            exhibitorId: $exhibitor,
            data: $request->validated(),
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return (new ExhibitorInviteeResource($invitee))
            ->response()
            ->setStatusCode(Response::HTTP_CREATED);
    }

    private function nullableString(mixed $value): ?string
    {
        return is_string($value) && $value !== '' ? $value : null;
    }
}
