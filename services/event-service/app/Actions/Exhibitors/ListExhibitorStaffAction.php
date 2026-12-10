<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Enums\UserRole;
use App\Models\Exhibitor;
use App\Models\ExhibitorStaff;
use App\Services\EventAuthorizationService;
use Illuminate\Database\Eloquent\Collection;

final readonly class ListExhibitorStaffAction
{
    public function __construct(
        private EventAuthorizationService $authorization,
    ) {}

    /**
     * @return Collection<int, ExhibitorStaff>
     */
    public function execute(
        string $exhibitorId,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
    ): Collection {
        $exhibitor = Exhibitor::query()
            ->with('event')
            ->findOrFail($exhibitorId);

        $this->authorization->assertCanManageExhibitorCatalog($exhibitor, $actorUserId, $actorRole, $jwtEventId);

        return ExhibitorStaff::query()
            ->where('exhibitor_id', $exhibitor->id)
            ->orderByDesc('created_at')
            ->get();
    }
}
