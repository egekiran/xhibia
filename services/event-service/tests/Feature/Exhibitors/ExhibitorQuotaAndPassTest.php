<?php

declare(strict_types=1);

namespace Tests\Feature\Exhibitors;

use App\Contracts\EventBusPublisher;
use App\Enums\ExhibitorStatus;
use App\Enums\UserRole;
use App\Models\Event;
use App\Models\Exhibitor;
use Illuminate\Support\Str;
use Tests\Feature\EventTestCase;

class ExhibitorQuotaAndPassTest extends EventTestCase
{
    public function test_organizer_can_set_and_update_quotas_while_exhibitor_cannot_edit_own_quota(): void
    {
        $organizerId = Str::uuid()->toString();
        $exhibitorOwnerId = Str::uuid()->toString();
        $event = Event::factory()->published()->create(['organizer_id' => $organizerId]);

        $createRes = $this->withToken($this->issueJwt(UserRole::Organizer, $organizerId, $event->id))
            ->postJson("/api/v1/events/{$event->id}/exhibitors", [
                'owner_user_id' => $exhibitorOwnerId,
                'company_name' => 'Atlas Robotics',
                'booth_number' => 'A07',
                'status' => ExhibitorStatus::Approved->value,
                'staff_quota' => 3,
                'invitee_quota' => 2,
            ]);

        $createRes
            ->assertCreated()
            ->assertJsonPath('data.staff_quota', 3)
            ->assertJsonPath('data.invitee_quota', 2)
            ->assertJsonPath('data.staff_count', 0)
            ->assertJsonPath('data.invitee_count', 0);

        $exhibitorId = (string) $createRes->json('data.id');

        // Exhibitor MUST NOT be able to raise their own quota.
        $this->withToken($this->issueJwt(UserRole::Exhibitor, $exhibitorOwnerId, $event->id))
            ->patchJson("/api/v1/exhibitors/{$exhibitorId}/quotas", [
                'staff_quota' => 99,
                'invitee_quota' => 99,
            ])
            ->assertForbidden();

        // Organizer CAN update quotas.
        $this->withToken($this->issueJwt(UserRole::Organizer, $organizerId, $event->id))
            ->patchJson("/api/v1/exhibitors/{$exhibitorId}/quotas", [
                'staff_quota' => 8,
                'invitee_quota' => 12,
            ])
            ->assertOk()
            ->assertJsonPath('data.staff_quota', 8)
            ->assertJsonPath('data.invitee_quota', 12);

        // Super admin CAN update quotas.
        $this->withToken($this->issueJwt(UserRole::SuperAdmin))
            ->patchJson("/api/v1/exhibitors/{$exhibitorId}/quotas", [
                'invitee_quota' => 1,
            ])
            ->assertOk()
            ->assertJsonPath('data.staff_quota', 8)
            ->assertJsonPath('data.invitee_quota', 1);
    }

    public function test_staff_and_invitee_quotas_duplicates_listing_and_event_dispatch(): void
    {
        $published = [];
        $fakePublisher = new class($published) implements EventBusPublisher
        {
            /** @var array<int, array{routing_key: string, payload: array<string, mixed>}> */
            public array $messages = [];

            public function publish(string $routingKey, array $payload): void
            {
                $this->messages[] = [
                    'routing_key' => $routingKey,
                    'payload' => $payload,
                ];
            }
        };
        $this->app->instance(EventBusPublisher::class, $fakePublisher);

        $organizerId = Str::uuid()->toString();
        $exhibitorOwnerId = Str::uuid()->toString();
        $event = Event::factory()->published()->create(['organizer_id' => $organizerId]);
        $exhibitor = Exhibitor::factory()->approved()->create([
            'event_id' => $event->id,
            'owner_user_id' => $exhibitorOwnerId,
            'company_name' => 'Helios Labs',
            'staff_quota' => 1,
            'invitee_quota' => 1,
        ]);

        $exhibitorToken = $this->issueJwt(UserRole::Exhibitor, $exhibitorOwnerId, $event->id);

        // 1. Add 1 staff member (within quota = 1, optional title omitted).
        $staffRes = $this->withToken($exhibitorToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/staff", [
                'name' => 'Selin Yilmaz',
                'email' => 'Selin@Helios.io',
            ]);

        $staffRes
            ->assertCreated()
            ->assertJsonPath('data.name', 'Selin Yilmaz')
            ->assertJsonPath('data.email', 'selin@helios.io')
            ->assertJsonPath('data.title', null);

        $staffId = (string) $staffRes->json('data.id');

        // Duplicate staff email -> 409 duplicate_staff_email.
        $this->withToken($exhibitorToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/staff", [
                'name' => 'Selin Duplicate',
                'email' => 'selin@helios.io',
            ])
            ->assertConflict()
            ->assertJsonPath('error', 'duplicate_staff_email');

        // Second distinct staff member -> 409 staff_quota_exceeded.
        $this->withToken($exhibitorToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/staff", [
                'name' => 'Can Demir',
                'email' => 'can@helios.io',
                'title' => 'Engineer',
            ])
            ->assertConflict()
            ->assertJsonPath('error', 'staff_quota_exceeded');

        // 2. Add 1 invitee (within quota = 1) using super_admin token.
        $superAdminToken = $this->issueJwt(UserRole::SuperAdmin);
        $inviteeRes = $this->withToken($superAdminToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/invitees", [
                'name' => 'Mert Kaya',
                'email' => 'mert@buyer.io',
                'company' => 'Buyer Holdings',
                'title' => 'Procurement Director',
            ]);

        $inviteeRes
            ->assertCreated()
            ->assertJsonPath('data.name', 'Mert Kaya')
            ->assertJsonPath('data.email', 'mert@buyer.io')
            ->assertJsonPath('data.company', 'Buyer Holdings')
            ->assertJsonPath('data.title', 'Procurement Director');

        $inviteeId = (string) $inviteeRes->json('data.id');

        // Duplicate invitee email -> 409 duplicate_invitee_email.
        $this->withToken($exhibitorToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/invitees", [
                'name' => 'Mert Duplicate',
                'email' => 'MERT@BUYER.IO',
            ])
            ->assertConflict()
            ->assertJsonPath('error', 'duplicate_invitee_email');

        // Second distinct invitee -> 409 invitee_quota_exceeded.
        $this->withToken($exhibitorToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/invitees", [
                'name' => 'Zeynep Overflow',
                'email' => 'zeynep@buyer.io',
            ])
            ->assertConflict()
            ->assertJsonPath('error', 'invitee_quota_exceeded');

        // 3. List endpoints return created records and public exhibitor listing reflects live counts.
        $this->withToken($exhibitorToken)
            ->getJson("/api/v1/exhibitors/{$exhibitor->id}/staff")
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $staffId);

        $this->withToken($exhibitorToken)
            ->getJson("/api/v1/exhibitors/{$exhibitor->id}/invitees")
            ->assertOk()
            ->assertJsonCount(1, 'data')
            ->assertJsonPath('data.0.id', $inviteeId);

        $this->getJson("/api/v1/events/{$event->slug}/exhibitors")
            ->assertOk()
            ->assertJsonPath('data.0.staff_count', 1)
            ->assertJsonPath('data.0.invitee_count', 1);

        // 4. Exactly 2 RabbitMQ messages dispatched (1 staff + 1 invitee; rejected requests published nothing).
        $this->assertCount(2, $fakePublisher->messages);

        $staffMsg = $fakePublisher->messages[0];
        $this->assertSame('exhibitor.pass_requested', $staffMsg['routing_key']);
        $this->assertSame("exhibitor-staff:{$staffId}", $staffMsg['payload']['idempotency_key']);
        $this->assertSame('staff', $staffMsg['payload']['pass_kind']);
        $this->assertSame('Helios Labs', $staffMsg['payload']['exhibitor_name']);
        $this->assertSame('Helios Labs', $staffMsg['payload']['attendee_company']);
        $this->assertSame('Selin Yilmaz', $staffMsg['payload']['attendee_name']);

        $inviteeMsg = $fakePublisher->messages[1];
        $this->assertSame('exhibitor.pass_requested', $inviteeMsg['routing_key']);
        $this->assertSame("exhibitor-invitee:{$inviteeId}", $inviteeMsg['payload']['idempotency_key']);
        $this->assertSame('invitee', $inviteeMsg['payload']['pass_kind']);
        $this->assertSame('Helios Labs', $inviteeMsg['payload']['exhibitor_name']);
        $this->assertSame('Buyer Holdings', $inviteeMsg['payload']['attendee_company']);
        $this->assertSame('Procurement Director', $inviteeMsg['payload']['attendee_title']);
    }
}
