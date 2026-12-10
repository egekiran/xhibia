<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Contracts\EventBusPublisher;
use App\Enums\UserRole;
use App\Exceptions\DomainConflictException;
use App\Models\Exhibitor;
use App\Models\ExhibitorStaff;
use App\Services\EventAuthorizationService;
use Illuminate\Support\Facades\DB;

final readonly class AddExhibitorStaffAction
{
    public function __construct(
        private EventAuthorizationService $authorization,
        private EventBusPublisher $publisher,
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
        /** @var array{exhibitor: Exhibitor, staff: ExhibitorStaff} $result */
        $result = DB::transaction(function () use (
            $exhibitorId,
            $data,
            $actorUserId,
            $actorRole,
            $jwtEventId,
        ): array {
            $exhibitor = Exhibitor::query()
                ->lockForUpdate()
                ->findOrFail($exhibitorId);

            $exhibitor->load('event');

            $this->authorization->assertCanManageExhibitorCatalog(
                $exhibitor,
                $actorUserId,
                $actorRole,
                $jwtEventId,
            );

            $email = strtolower(trim((string) $data['email']));

            $alreadyExists = ExhibitorStaff::query()
                ->where('exhibitor_id', $exhibitor->id)
                ->where('email', $email)
                ->exists();

            if ($alreadyExists) {
                throw new DomainConflictException(
                    'duplicate_staff_email',
                    'This email is already registered as staff for this exhibitor.',
                );
            }

            $currentCount = ExhibitorStaff::query()
                ->where('exhibitor_id', $exhibitor->id)
                ->count();

            if ($currentCount >= $exhibitor->staff_quota) {
                throw new DomainConflictException(
                    'staff_quota_exceeded',
                    'Exhibitor staff quota has been reached.',
                );
            }

            $rawTitle = isset($data['title']) && is_string($data['title']) ? trim($data['title']) : null;
            $title = $rawTitle !== '' ? $rawTitle : null;

            $staff = ExhibitorStaff::query()->create([
                'event_id' => $exhibitor->event_id,
                'exhibitor_id' => $exhibitor->id,
                'full_name' => trim((string) $data['full_name']),
                'email' => $email,
                'title' => $title,
            ]);

            return [
                'exhibitor' => $exhibitor,
                'staff' => $staff,
            ];
        });

        $exhibitor = $result['exhibitor'];
        $staff = $result['staff'];

        $this->publisher->publish('exhibitor.pass_requested', [
            'event_type' => 'exhibitor.pass_requested',
            'idempotency_key' => "exhibitor-staff:{$staff->id}",
            'event_id' => $exhibitor->event_id,
            'exhibitor_id' => $exhibitor->id,
            'exhibitor_name' => $exhibitor->company_name,
            'pass_kind' => 'staff',
            'attendee_name' => $staff->full_name,
            'attendee_email' => $staff->email,
            'attendee_company' => $exhibitor->company_name,
            'attendee_title' => $staff->title,
        ]);

        return $staff;
    }
}
