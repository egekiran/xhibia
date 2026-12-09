<?php

declare(strict_types=1);

namespace Tests\Feature\Exhibitors;

use App\Enums\ExhibitorStatus;
use App\Enums\UserRole;
use App\Models\Event;
use App\Models\Exhibitor;
use Illuminate\Support\Str;
use Tests\Feature\EventTestCase;

class ExhibitorManagementTest extends EventTestCase
{
    public function test_organizer_and_super_admin_can_create_exhibitors_for_event(): void
    {
        $organizerId = Str::uuid()->toString();
        $exhibitorOwnerId = Str::uuid()->toString();
        $event = Event::factory()->create(['organizer_id' => $organizerId]);

        $response = $this->withToken($this->issueJwt(UserRole::Organizer, $organizerId, $event->id))
            ->postJson("/api/v1/events/{$event->id}/exhibitors", [
                'owner_user_id' => $exhibitorOwnerId,
                'company_name' => 'Quantum Hardware Ltd',
                'booth_number' => 'B12',
                'description' => 'Precision badge printers.',
                'website' => 'https://quantum.example.com',
                'status' => ExhibitorStatus::Approved->value,
            ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.event_id', $event->id)
            ->assertJsonPath('data.owner_user_id', $exhibitorOwnerId)
            ->assertJsonPath('data.company_name', 'Quantum Hardware Ltd')
            ->assertJsonPath('data.status', ExhibitorStatus::Approved->value);

        // Unrelated organizer cannot add exhibitors to this event.
        $this->withToken($this->issueJwt(UserRole::Organizer, Str::uuid()->toString()))
            ->postJson("/api/v1/events/{$event->id}/exhibitors", [
                'company_name' => 'Intruder LLC',
            ])
            ->assertForbidden();
    }

    public function test_owning_exhibitor_and_organizer_can_add_staff_and_invitees(): void
    {
        $organizerId = Str::uuid()->toString();
        $exhibitorOwnerId = Str::uuid()->toString();
        $otherExhibitorUserId = Str::uuid()->toString();

        $event = Event::factory()->create(['organizer_id' => $organizerId]);
        $exhibitor = Exhibitor::factory()->approved()->create([
            'event_id' => $event->id,
            'owner_user_id' => $exhibitorOwnerId,
        ]);

        // Owning exhibitor adds staff.
        $this->withToken($this->issueJwt(UserRole::Exhibitor, $exhibitorOwnerId, $event->id))
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/staff", [
                'full_name' => 'Ada Lovelace',
                'email' => 'Ada@Quantum.Example.com',
                'title' => 'Lead Engineer',
            ])
            ->assertCreated()
            ->assertJsonPath('data.event_id', $event->id)
            ->assertJsonPath('data.exhibitor_id', $exhibitor->id)
            ->assertJsonPath('data.email', 'ada@quantum.example.com');

        // Owning organizer adds invitee.
        $this->withToken($this->issueJwt(UserRole::Organizer, $organizerId, $event->id))
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/invitees", [
                'full_name' => 'Grace Hopper',
                'email' => 'grace@navy.example.com',
                'company_name' => 'COBOL Systems',
            ])
            ->assertCreated()
            ->assertJsonPath('data.event_id', $event->id)
            ->assertJsonPath('data.exhibitor_id', $exhibitor->id)
            ->assertJsonPath('data.company_name', 'COBOL Systems');

        // Different exhibitor user is forbidden.
        $this->withToken($this->issueJwt(UserRole::Exhibitor, $otherExhibitorUserId, $event->id))
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/staff", [
                'full_name' => 'Unauthorized Staff',
                'email' => 'nope@example.com',
                'title' => 'Sneaky',
            ])
            ->assertForbidden();

        // Visitor role is forbidden.
        $this->withToken($this->issueJwt(UserRole::Visitor))
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/invitees", [
                'full_name' => 'Visitor Invitee',
                'email' => 'visitor@example.com',
            ])
            ->assertForbidden();
    }

    public function test_cross_event_exhibitor_token_cannot_access_another_events_exhibitor(): void
    {
        $ownerId = Str::uuid()->toString();
        $eventA = Event::factory()->create();
        $eventB = Event::factory()->create();

        $exhibitorInA = Exhibitor::factory()->approved()->create([
            'event_id' => $eventA->id,
            'owner_user_id' => $ownerId,
        ]);

        // Even with matching owner_user_id, a JWT scoped to Event B cannot see Event A's exhibitor under RLS.
        $this->withToken($this->issueJwt(UserRole::Exhibitor, $ownerId, $eventB->id))
            ->postJson("/api/v1/exhibitors/{$exhibitorInA->id}/staff", [
                'full_name' => 'Cross Tenant Attempt',
                'email' => 'cross@example.com',
                'title' => 'Blocked',
            ])
            ->assertNotFound();
    }
}
