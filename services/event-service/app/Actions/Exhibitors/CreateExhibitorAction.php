<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Enums\ExhibitorStatus;
use App\Enums\UserRole;
use App\Models\Event;
use App\Models\Exhibitor;
use App\Services\EventAuthorizationService;

final readonly class CreateExhibitorAction
{
    public function __construct(
        private EventAuthorizationService $authorization,
    ) {}

    /**
     * @param  array<string, mixed>  $data
     */
    public function execute(
        Event $event,
        array $data,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
    ): Exhibitor {
        $this->authorization->assertCanManageEvent($event, $actorUserId, $actorRole, $jwtEventId);

        $exhibitor = Exhibitor::query()->create([
            'event_id' => $event->id,
            'owner_user_id' => isset($data['owner_user_id']) ? (string) $data['owner_user_id'] : null,
            'company_name' => trim((string) $data['company_name']),
            'booth_number' => isset($data['booth_number']) ? trim((string) $data['booth_number']) : null,
            'description' => isset($data['description']) ? (string) $data['description'] : null,
            'website' => isset($data['website']) ? trim((string) $data['website']) : null,
            'status' => isset($data['status'])
                ? ExhibitorStatus::from((string) $data['status'])
                : ExhibitorStatus::Pending,
            'staff_quota' => isset($data['staff_quota'])
                ? (int) $data['staff_quota']
                : Exhibitor::DEFAULT_STAFF_QUOTA,
            'invitee_quota' => isset($data['invitee_quota'])
                ? (int) $data['invitee_quota']
                : Exhibitor::DEFAULT_INVITEE_QUOTA,
        ]);

        return $exhibitor->loadCount(['staff', 'invitees']);
    }
}
