<?php

declare(strict_types=1);

namespace Tests\Feature\Events;

use App\Enums\EventStatus;
use App\Enums\EventType;
use App\Enums\UserRole;
use App\Models\Event;
use App\Models\Exhibitor;
use App\Services\JwtVerifierService;
use Carbon\CarbonImmutable;
use Illuminate\Support\Facades\Http;
use Illuminate\Support\Str;
use Tests\Feature\EventTestCase;

class EventManagementTest extends EventTestCase
{
    public function test_super_admin_can_create_event_and_assign_organizer(): void
    {
        $organizerId = Str::uuid()->toString();
        $token = $this->issueJwt(UserRole::SuperAdmin);

        $response = $this->withToken($token)->postJson('/api/v1/events', [
            'organizer_id' => $organizerId,
            'title' => 'Xhibia Tech Summit 2027',
            'slug' => 'xhibia-tech-summit-2027',
            'description' => 'Flagship polyglot engineering exhibition.',
            'venue' => 'Istanbul Congress Center',
            'starts_at' => CarbonImmutable::now()->addDays(30)->toISOString(),
            'ends_at' => CarbonImmutable::now()->addDays(33)->toISOString(),
            'status' => EventStatus::Draft->value,
        ]);

        $response
            ->assertCreated()
            ->assertJsonPath('data.organizer_id', $organizerId)
            ->assertJsonPath('data.title', 'Xhibia Tech Summit 2027')
            ->assertJsonPath('data.slug', 'xhibia-tech-summit-2027')
            ->assertJsonPath('data.status', EventStatus::Draft->value);

        $this->assertDatabaseHas('events', [
            'slug' => 'xhibia-tech-summit-2027',
            'organizer_id' => $organizerId,
        ]);
    }

    public function test_non_super_admin_cannot_create_event(): void
    {
        $payload = [
            'organizer_id' => Str::uuid()->toString(),
            'title' => 'Unauthorized Expo',
            'venue' => 'Hall A',
            'starts_at' => CarbonImmutable::now()->addDays(5)->toISOString(),
            'ends_at' => CarbonImmutable::now()->addDays(6)->toISOString(),
        ];

        $this->postJson('/api/v1/events', $payload)->assertUnauthorized();

        $this->withToken($this->issueJwt(UserRole::Organizer))
            ->postJson('/api/v1/events', $payload)
            ->assertForbidden();

        $this->withToken($this->issueJwt(UserRole::Visitor))
            ->postJson('/api/v1/events', $payload)
            ->assertForbidden();
    }

    public function test_invalid_forged_and_expired_jwts_are_rejected(): void
    {
        $event = Event::factory()->create();

        $this->withToken('malformed.jwt.token')
            ->patchJson("/api/v1/events/{$event->id}", ['title' => 'Bad'])
            ->assertUnauthorized();

        [$otherPrivateKey] = self::generateRsaKeyPair();
        $forgedToken = $this->issueJwt(UserRole::SuperAdmin, privateKeyOverride: $otherPrivateKey);

        $this->withToken($forgedToken)
            ->patchJson("/api/v1/events/{$event->id}", ['title' => 'Forged'])
            ->assertUnauthorized();

        $expiredToken = $this->issueJwt(UserRole::SuperAdmin, ttlSeconds: -60);

        $this->withToken($expiredToken)
            ->patchJson("/api/v1/events/{$event->id}", ['title' => 'Expired'])
            ->assertUnauthorized();
    }

    public function test_jwt_verifier_fetches_and_caches_public_key_from_auth_service(): void
    {
        config()->set('jwt.public_key', null);
        config()->set('jwt.public_key_url', 'http://auth-service:8001/api/v1/auth/public-key');

        app(JwtVerifierService::class)->forgetCachedPublicKey();

        Http::fake([
            'http://auth-service:8001/api/v1/auth/public-key' => Http::response([
                'algorithm' => 'RS256',
                'issuer' => 'xhibia-auth',
                'public_key' => $this->publicKeyPem(),
            ], 200),
        ]);

        $token = $this->issueJwt(UserRole::SuperAdmin);
        $verifier = app(JwtVerifierService::class);

        $payload1 = $verifier->verify($token);
        $payload2 = $verifier->verify($token);

        $this->assertSame(UserRole::SuperAdmin, $payload1->role);
        $this->assertSame($payload1->sub, $payload2->sub);

        Http::assertSentCount(1);
    }

    public function test_owning_organizer_and_super_admin_can_update_event_while_other_organizer_is_forbidden(): void
    {
        $ownerId = Str::uuid()->toString();
        $otherOrganizerId = Str::uuid()->toString();

        $event = Event::factory()->create([
            'organizer_id' => $ownerId,
            'status' => EventStatus::Draft,
        ]);

        // Different organizer is forbidden.
        $this->withToken($this->issueJwt(UserRole::Organizer, $otherOrganizerId))
            ->patchJson("/api/v1/events/{$event->id}", ['title' => 'Hijacked'])
            ->assertForbidden();

        // Owning organizer can publish the event.
        $this->withToken($this->issueJwt(UserRole::Organizer, $ownerId, $event->id))
            ->patchJson("/api/v1/events/{$event->id}", [
                'title' => 'Updated by Organizer',
                'status' => EventStatus::Published->value,
            ])
            ->assertOk()
            ->assertJsonPath('data.title', 'Updated by Organizer')
            ->assertJsonPath('data.status', EventStatus::Published->value);

        // Super admin can archive it.
        $this->withToken($this->issueJwt(UserRole::SuperAdmin))
            ->patchJson("/api/v1/events/{$event->id}", [
                'status' => EventStatus::Archived->value,
            ])
            ->assertOk()
            ->assertJsonPath('data.status', EventStatus::Archived->value);
    }

    public function test_public_endpoints_expose_only_published_events_and_approved_exhibitors(): void
    {
        $published = Event::factory()->published()->create(['slug' => 'public-expo']);
        $draft = Event::factory()->create(['slug' => 'secret-draft']);
        $otherPublished = Event::factory()->published()->create(['slug' => 'other-expo']);

        $approvedExhibitor = Exhibitor::factory()->approved()->create([
            'event_id' => $published->id,
            'company_name' => 'Alpha Robotics',
        ]);
        Exhibitor::factory()->create([
            'event_id' => $published->id,
            'company_name' => 'Pending Corp',
        ]);
        Exhibitor::factory()->approved()->create([
            'event_id' => $otherPublished->id,
            'company_name' => 'Other Event Inc',
        ]);

        // List published events only.
        $listResponse = $this->getJson('/api/v1/events')->assertOk();
        $slugs = collect($listResponse->json('data'))->pluck('slug')->all();
        $this->assertContains('public-expo', $slugs);
        $this->assertContains('other-expo', $slugs);
        $this->assertNotContains('secret-draft', $slugs);

        // Show published event by slug; draft returns 404.
        $this->getJson('/api/v1/events/public-expo')
            ->assertOk()
            ->assertJsonPath('data.id', $published->id)
            ->assertJsonPath('data.event_type', EventType::Exhibition->value)
            ->assertJsonPath('data.settings', EventType::Exhibition->defaultSettings());

        $this->getJson("/api/v1/events/{$draft->slug}")->assertNotFound();

        // List approved exhibitors for published event.
        $exhibitorsResponse = $this->getJson('/api/v1/events/public-expo/exhibitors')->assertOk();
        $this->assertCount(1, $exhibitorsResponse->json('data'));
        $this->assertSame($approvedExhibitor->id, $exhibitorsResponse->json('data.0.id'));
    }

    public function test_event_creation_populates_preset_defaults_per_event_type(): void
    {
        $token = $this->issueJwt(UserRole::SuperAdmin);
        $organizerId = Str::uuid()->toString();

        // Default event_type falls back to exhibition when omitted.
        $defaultResponse = $this->withToken($token)->postJson('/api/v1/events', [
            'organizer_id' => $organizerId,
            'title' => 'Default Expo',
            'venue' => 'Hall 1',
            'starts_at' => CarbonImmutable::now()->addDays(10)->toISOString(),
            'ends_at' => CarbonImmutable::now()->addDays(12)->toISOString(),
        ]);

        $defaultResponse
            ->assertCreated()
            ->assertJsonPath('data.event_type', EventType::Exhibition->value)
            ->assertJsonPath('data.settings', [
                'has_exhibitors' => true,
                'requires_badge_printing' => true,
                'allow_walk_in_sales' => true,
                'collect_company_info' => true,
            ]);

        $expectedPresets = [
            EventType::Exhibition->value => [
                'has_exhibitors' => true,
                'requires_badge_printing' => true,
                'allow_walk_in_sales' => true,
                'collect_company_info' => true,
            ],
            EventType::Conference->value => [
                'has_exhibitors' => true,
                'requires_badge_printing' => true,
                'allow_walk_in_sales' => true,
                'collect_company_info' => true,
            ],
            EventType::Concert->value => [
                'has_exhibitors' => false,
                'requires_badge_printing' => false,
                'allow_walk_in_sales' => false,
                'collect_company_info' => false,
            ],
            EventType::Gallery->value => [
                'has_exhibitors' => false,
                'requires_badge_printing' => false,
                'allow_walk_in_sales' => true,
                'collect_company_info' => false,
            ],
        ];

        foreach ($expectedPresets as $type => $expectedSettings) {
            $slug = "preset-{$type}-event";
            $this->withToken($token)
                ->postJson('/api/v1/events', [
                    'organizer_id' => $organizerId,
                    'title' => ucfirst($type).' Event',
                    'slug' => $slug,
                    'venue' => 'Main Venue',
                    'starts_at' => CarbonImmutable::now()->addDays(15)->toISOString(),
                    'ends_at' => CarbonImmutable::now()->addDays(16)->toISOString(),
                    'status' => EventStatus::Published->value,
                    'event_type' => $type,
                ])
                ->assertCreated()
                ->assertJsonPath('data.event_type', $type)
                ->assertJsonPath('data.settings', $expectedSettings);

            $this->getJson("/api/v1/events/{$slug}")
                ->assertOk()
                ->assertJsonPath('data.event_type', $type)
                ->assertJsonPath('data.settings', $expectedSettings);
        }
    }

    public function test_partial_settings_overrides_and_legacy_null_settings_resolve_cleanly(): void
    {
        $organizerId = Str::uuid()->toString();
        $adminToken = $this->issueJwt(UserRole::SuperAdmin);
        $organizerToken = $this->issueJwt(UserRole::Organizer, $organizerId);

        // Create concert with a single overridden capability flag.
        $createResponse = $this->withToken($adminToken)
            ->postJson('/api/v1/events', [
                'organizer_id' => $organizerId,
                'title' => 'Acoustic Night',
                'slug' => 'acoustic-night',
                'venue' => 'City Arena',
                'starts_at' => CarbonImmutable::now()->addDays(20)->toISOString(),
                'ends_at' => CarbonImmutable::now()->addDays(21)->toISOString(),
                'status' => EventStatus::Published->value,
                'event_type' => EventType::Concert->value,
                'settings' => [
                    'allow_walk_in_sales' => true,
                ],
            ])
            ->assertCreated()
            ->assertJsonPath('data.event_type', EventType::Concert->value)
            ->assertJsonPath('data.settings', [
                'has_exhibitors' => false,
                'requires_badge_printing' => false,
                'allow_walk_in_sales' => true,
                'collect_company_info' => false,
            ]);

        $eventId = (string) $createResponse->json('data.id');

        // Partial settings update preserves existing overrides while updating specified flags.
        $this->withToken($organizerToken)
            ->patchJson("/api/v1/events/{$eventId}", [
                'settings' => [
                    'requires_badge_printing' => true,
                ],
            ])
            ->assertOk()
            ->assertJsonPath('data.event_type', EventType::Concert->value)
            ->assertJsonPath('data.settings', [
                'has_exhibitors' => false,
                'requires_badge_printing' => true,
                'allow_walk_in_sales' => true,
                'collect_company_info' => false,
            ]);

        // Switching event_type with partial override merges over the new type's preset defaults.
        $this->withToken($organizerToken)
            ->patchJson("/api/v1/events/{$eventId}", [
                'event_type' => EventType::Conference->value,
                'settings' => [
                    'collect_company_info' => false,
                ],
            ])
            ->assertOk()
            ->assertJsonPath('data.event_type', EventType::Conference->value)
            ->assertJsonPath('data.settings', [
                'has_exhibitors' => true,
                'requires_badge_printing' => true,
                'allow_walk_in_sales' => true,
                'collect_company_info' => false,
            ]);

        // Legacy row with NULL settings still resolves all 4 boolean keys from its event_type preset.
        $legacyEvent = Event::factory()->published()->create([
            'slug' => 'legacy-null-settings',
            'event_type' => EventType::Exhibition,
            'settings' => null,
        ]);

        $this->getJson("/api/v1/events/{$legacyEvent->slug}")
            ->assertOk()
            ->assertJsonPath('data.event_type', EventType::Exhibition->value)
            ->assertJsonPath('data.settings', EventType::Exhibition->defaultSettings());
    }

    public function test_invalid_event_type_or_settings_are_rejected_with_422(): void
    {
        $token = $this->issueJwt(UserRole::SuperAdmin);
        $event = Event::factory()->create();

        $this->withToken($token)
            ->postJson('/api/v1/events', [
                'organizer_id' => Str::uuid()->toString(),
                'title' => 'Invalid Type Event',
                'venue' => 'Hall B',
                'starts_at' => CarbonImmutable::now()->addDays(5)->toISOString(),
                'ends_at' => CarbonImmutable::now()->addDays(6)->toISOString(),
                'event_type' => 'festival',
            ])
            ->assertUnprocessable()
            ->assertJsonValidationErrors(['event_type']);

        $this->withToken($token)
            ->patchJson("/api/v1/events/{$event->id}", [
                'event_type' => 'hackathon',
            ])
            ->assertUnprocessable()
            ->assertJsonValidationErrors(['event_type']);

        $this->withToken($token)
            ->patchJson("/api/v1/events/{$event->id}", [
                'settings' => [
                    'has_exhibitors' => 'not-a-bool',
                ],
            ])
            ->assertUnprocessable()
            ->assertJsonValidationErrors(['settings.has_exhibitors']);
    }

    public function test_event_max_capacity_validation_and_serialization(): void
    {
        $organizerId = Str::uuid()->toString();
        $adminToken = $this->issueJwt(UserRole::SuperAdmin);
        $organizerToken = $this->issueJwt(UserRole::Organizer, $organizerId);

        // Reject invalid max_capacity (< 1) on create.
        $this->withToken($adminToken)
            ->postJson('/api/v1/events', [
                'organizer_id' => $organizerId,
                'title' => 'Zero Capacity Event',
                'venue' => 'Hall C',
                'starts_at' => CarbonImmutable::now()->addDays(10)->toISOString(),
                'ends_at' => CarbonImmutable::now()->addDays(11)->toISOString(),
                'max_capacity' => 0,
            ])
            ->assertUnprocessable()
            ->assertJsonValidationErrors(['max_capacity']);

        // Create published event with max_capacity = 500.
        $createResponse = $this->withToken($adminToken)
            ->postJson('/api/v1/events', [
                'organizer_id' => $organizerId,
                'title' => 'Capped Concert Hall',
                'slug' => 'capped-concert-hall',
                'venue' => 'Symphony Hall',
                'starts_at' => CarbonImmutable::now()->addDays(10)->toISOString(),
                'ends_at' => CarbonImmutable::now()->addDays(11)->toISOString(),
                'status' => EventStatus::Published->value,
                'event_type' => EventType::Concert->value,
                'max_capacity' => 500,
            ])
            ->assertCreated()
            ->assertJsonPath('data.max_capacity', 500);

        $eventId = (string) $createResponse->json('data.id');

        // Public endpoint exposes max_capacity.
        $this->getJson('/api/v1/events/capped-concert-hall')
            ->assertOk()
            ->assertJsonPath('data.max_capacity', 500);

        // Reject negative max_capacity on update.
        $this->withToken($organizerToken)
            ->patchJson("/api/v1/events/{$eventId}", ['max_capacity' => -10])
            ->assertUnprocessable()
            ->assertJsonValidationErrors(['max_capacity']);

        // Organizer can update and clear max_capacity back to null.
        $this->withToken($organizerToken)
            ->patchJson("/api/v1/events/{$eventId}", ['max_capacity' => 750])
            ->assertOk()
            ->assertJsonPath('data.max_capacity', 750);

        $this->withToken($organizerToken)
            ->patchJson("/api/v1/events/{$eventId}", ['max_capacity' => null])
            ->assertOk()
            ->assertJsonPath('data.max_capacity', null);
    }
}
