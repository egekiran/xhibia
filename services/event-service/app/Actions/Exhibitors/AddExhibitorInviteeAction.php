<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Contracts\EventBusPublisher;
use App\Enums\UserRole;
use App\Exceptions\DomainConflictException;
use App\Models\Exhibitor;
use App\Models\ExhibitorInvitee;
use App\Services\EventAuthorizationService;
use Illuminate\Support\Facades\DB;

final readonly class AddExhibitorInviteeAction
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
    ): ExhibitorInvitee {
        /** @var array{exhibitor: Exhibitor, invitee: ExhibitorInvitee} $result */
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

            $alreadyExists = ExhibitorInvitee::query()
                ->where('exhibitor_id', $exhibitor->id)
                ->where('email', $email)
                ->exists();

            if ($alreadyExists) {
                throw new DomainConflictException(
                    'duplicate_invitee_email',
                    'This email has already been invited by this exhibitor.',
                );
            }

            $currentCount = ExhibitorInvitee::query()
                ->where('exhibitor_id', $exhibitor->id)
                ->count();

            if ($currentCount >= $exhibitor->invitee_quota) {
                throw new DomainConflictException(
                    'invitee_quota_exceeded',
                    'Exhibitor invitee quota has been reached.',
                );
            }

            $rawCompany = isset($data['company_name']) && is_string($data['company_name'])
                ? trim($data['company_name'])
                : null;
            $company = $rawCompany !== '' ? $rawCompany : null;

            $rawTitle = isset($data['title']) && is_string($data['title'])
                ? trim($data['title'])
                : null;
            $title = $rawTitle !== '' ? $rawTitle : null;

            $invitee = ExhibitorInvitee::query()->create([
                'event_id' => $exhibitor->event_id,
                'exhibitor_id' => $exhibitor->id,
                'full_name' => trim((string) $data['full_name']),
                'email' => $email,
                'company_name' => $company,
                'title' => $title,
            ]);

            return [
                'exhibitor' => $exhibitor,
                'invitee' => $invitee,
            ];
        });

        $exhibitor = $result['exhibitor'];
        $invitee = $result['invitee'];

        $this->publisher->publish('exhibitor.pass_requested', [
            'event_type' => 'exhibitor.pass_requested',
            'idempotency_key' => "exhibitor-invitee:{$invitee->id}",
            'event_id' => $exhibitor->event_id,
            'exhibitor_id' => $exhibitor->id,
            'exhibitor_name' => $exhibitor->company_name,
            'pass_kind' => 'invitee',
            'attendee_name' => $invitee->full_name,
            'attendee_email' => $invitee->email,
            'attendee_company' => $invitee->company_name,
            'attendee_title' => $invitee->title,
        ]);

        return $invitee;
    }
}
