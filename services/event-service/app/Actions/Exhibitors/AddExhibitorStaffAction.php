<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Enums\UserRole;
use App\Models\Exhibitor;
use App\Models\ExhibitorStaff;
use App\Services\EventAuthorizationService;

final readonly class AddExhibitorStaffAction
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
    ): ExhibitorStaff {
        $exhibitor = Exhibitor::query()
            ->with('event')
            ->findOrFail($exhibitorId);

        $this->authorization->assertCanManageExhibitor($exhibitor, $actorUserId, $actorRole, $jwtEventId);

        return ExhibitorStaff::query()->create([
            'event_id' => $exhibitor->event_id,
            'exhibitor_id' => $exhibitor->id,
            'full_name' => trim((string) $data['full_name']),
            'email' => strtolower(trim((string) $data['email'])),
            'title' => trim((string) $data['title']),
        ]);
    }
}
