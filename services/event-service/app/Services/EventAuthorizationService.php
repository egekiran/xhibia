<?php

declare(strict_types=1);

namespace App\Services;

use App\Enums\UserRole;
use App\Models\Event;
use App\Models\Exhibitor;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

class EventAuthorizationService
{
    public function assertCanManageEvent(Event $event, string $userId, UserRole $role, ?string $jwtEventId): void
    {
        if ($role === UserRole::SuperAdmin) {
            return;
        }

        if ($role === UserRole::Organizer) {
            $ownsEvent = $event->organizer_id === $userId;
            $matchesScopedToken = $jwtEventId === null || $jwtEventId === $event->id;

            if ($ownsEvent && $matchesScopedToken) {
                return;
            }
        }

        throw new AccessDeniedHttpException('Forbidden: you do not have permission to manage this event.');
    }

    public function assertCanManageExhibitor(Exhibitor $exhibitor, string $userId, UserRole $role, ?string $jwtEventId): void
    {
        if ($jwtEventId !== null && $jwtEventId !== $exhibitor->event_id) {
            throw new AccessDeniedHttpException('Forbidden: token event scope does not match exhibitor event.');
        }

        if ($role === UserRole::Organizer && $exhibitor->event->organizer_id === $userId) {
            return;
        }

        if ($role === UserRole::Exhibitor && $exhibitor->owner_user_id === $userId) {
            return;
        }

        throw new AccessDeniedHttpException('Forbidden: you do not have permission to manage this exhibitor.');
    }

    public function assertCanManageExhibitorCatalog(
        Exhibitor $exhibitor,
        string $userId,
        UserRole $role,
        ?string $jwtEventId,
    ): void {
        if ($role === UserRole::SuperAdmin) {
            return;
        }

        $this->assertCanManageExhibitor($exhibitor, $userId, $role, $jwtEventId);
    }
}
