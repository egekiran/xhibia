<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Enums\UserRole;
use App\Models\Exhibitor;
use App\Models\ExhibitorInvitee;
use App\Services\EventAuthorizationService;

final readonly class AddExhibitorInviteeAction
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
    ): ExhibitorInvitee {
        $exhibitor = Exhibitor::query()
            ->with('event')
            ->findOrFail($exhibitorId);

        $this->authorization->assertCanManageExhibitor($exhibitor, $actorUserId, $actorRole, $jwtEventId);

        return ExhibitorInvitee::query()->create([
            'event_id' => $exhibitor->event_id,
            'exhibitor_id' => $exhibitor->id,
            'full_name' => trim((string) $data['full_name']),
            'email' => strtolower(trim((string) $data['email'])),
            'company_name' => isset($data['company_name']) ? trim((string) $data['company_name']) : null,
        ]);
    }
}
