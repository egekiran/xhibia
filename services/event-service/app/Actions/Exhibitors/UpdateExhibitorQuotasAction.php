<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Enums\UserRole;
use App\Models\Exhibitor;
use App\Services\EventAuthorizationService;

final readonly class UpdateExhibitorQuotasAction
{
    public function __construct(
        private EventAuthorizationService $authorization,
    ) {}

    /**
     * @param  array<string, mixed>  $data
     */
    public function execute(
        string $exhibitorId,
        array $data,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
    ): Exhibitor {
        $exhibitor = Exhibitor::query()
            ->with('event')
            ->findOrFail($exhibitorId);

        $this->authorization->assertCanManageEvent($exhibitor->event, $actorUserId, $actorRole, $jwtEventId);

        if (array_key_exists('staff_quota', $data)) {
            $exhibitor->staff_quota = (int) $data['staff_quota'];
        }

        if (array_key_exists('invitee_quota', $data)) {
            $exhibitor->invitee_quota = (int) $data['invitee_quota'];
        }

        $exhibitor->save();

        return $exhibitor->loadCount(['staff', 'invitees']);
    }
}
