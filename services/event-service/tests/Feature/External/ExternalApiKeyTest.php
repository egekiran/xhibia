<?php

declare(strict_types=1);

namespace Tests\Feature\External;

use App\Enums\UserRole;
use App\Models\Event;
use App\Models\EventApiKey;
use App\Models\Exhibitor;
use Illuminate\Support\Str;
use Tests\Feature\EventTestCase;

class ExternalApiKeyTest extends EventTestCase
{
    public function test_organizer_can_generate_api_key_and_fetch_scoped_approved_exhibitors(): void
    {
        $organizerId = Str::uuid()->toString();
        $eventA = Event::factory()->published()->create(['organizer_id' => $organizerId]);
        $eventB = Event::factory()->published()->create();

        $approvedA = Exhibitor::factory()->approved()->create([
            'event_id' => $eventA->id,
            'company_name' => 'Event A Approved',
        ]);
        Exhibitor::factory()->create([
            'event_id' => $eventA->id,
            'company_name' => 'Event A Pending',
        ]);
        Exhibitor::factory()->approved()->create([
            'event_id' => $eventB->id,
            'company_name' => 'Event B Approved',
        ]);

        // Generate API key for Event A.
        $createKeyResponse = $this->withToken($this->issueJwt(UserRole::Organizer, $organizerId, $eventA->id))
            ->postJson("/api/v1/events/{$eventA->id}/api-keys", [
                'name' => 'Official Event Website',
            ]);

        $createKeyResponse
            ->assertCreated()
            ->assertJsonPath('data.event_id', $eventA->id)
            ->assertJsonPath('data.name', 'Official Event Website')
            ->assertJsonPath('data.is_active', true);

        $plainTextKey = (string) $createKeyResponse->json('data.api_key');
        $this->assertStringStartsWith('evt_live_', $plainTextKey);

        $storedKey = EventApiKey::query()->findOrFail($createKeyResponse->json('data.id'));
        $this->assertSame(hash('sha256', $plainTextKey), $storedKey->key_hash);
        $this->assertNotSame($plainTextKey, $storedKey->key_hash);
        $this->assertNull($storedKey->last_used_at);

        // Fetch approved exhibitors via headless X-Event-API-Key header.
        $externalResponse = $this->withHeader('X-Event-API-Key', $plainTextKey)
            ->getJson('/api/v1/events/external/exhibitors');

        $externalResponse->assertOk();
        $this->assertCount(1, $externalResponse->json('data'));
        $this->assertSame($approvedA->id, $externalResponse->json('data.0.id'));
        $this->assertSame('Event A Approved', $externalResponse->json('data.0.company_name'));

        $storedKey->refresh();
        $this->assertNotNull($storedKey->last_used_at);

        // Deactivated API key is rejected.
        $storedKey->update(['is_active' => false]);

        $this->withHeader('X-Event-API-Key', $plainTextKey)
            ->getJson('/api/v1/events/external/exhibitors')
            ->assertUnauthorized();
    }

    public function test_external_endpoint_rejects_missing_or_invalid_api_key(): void
    {
        $this->getJson('/api/v1/events/external/exhibitors')->assertUnauthorized();

        $this->withHeader('X-Event-API-Key', 'evt_live_invalid_key_12345')
            ->getJson('/api/v1/events/external/exhibitors')
            ->assertUnauthorized();
    }

    public function test_health_endpoint_returns_database_connected(): void
    {
        $this->getJson('/health')
            ->assertOk()
            ->assertExactJson([
                'status' => 'ok',
                'service' => 'event-service',
                'dependencies' => [
                    'postgres' => 'connected',
                    'mongodb' => 'connected',
                ],
            ]);
    }
}
