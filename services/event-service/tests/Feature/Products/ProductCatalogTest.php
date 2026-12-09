<?php

declare(strict_types=1);

namespace Tests\Feature\Products;

use App\Enums\UserRole;
use App\Models\Event;
use App\Models\EventApiKey;
use App\Models\Exhibitor;
use App\Services\MongoCatalogClient;
use Illuminate\Support\Str;
use Tests\Feature\EventTestCase;

class ProductCatalogTest extends EventTestCase
{
    protected function setUp(): void
    {
        parent::setUp();

        $mongo = app(MongoCatalogClient::class);
        $mongo->reset();
        $mongo->productsCollection()->deleteMany([]);
    }

    public function test_exhibitors_can_store_completely_different_attribute_schemas_and_indexes_exist(): void
    {
        $organizerId = Str::uuid()->toString();
        $electronicsOwnerId = Str::uuid()->toString();
        $textileOwnerId = Str::uuid()->toString();

        $event = Event::factory()->published()->create(['organizer_id' => $organizerId]);

        $electronicsExhibitor = Exhibitor::factory()->approved()->create([
            'event_id' => $event->id,
            'owner_user_id' => $electronicsOwnerId,
            'company_name' => 'VoltCore Electronics',
        ]);

        $textileExhibitor = Exhibitor::factory()->approved()->create([
            'event_id' => $event->id,
            'owner_user_id' => $textileOwnerId,
            'company_name' => 'Aegean Looms',
        ]);

        // 1. Electronics product with electrical specs.
        $electronicsRes = $this->withToken($this->issueJwt(UserRole::Exhibitor, $electronicsOwnerId, $event->id))
            ->postJson("/api/v1/exhibitors/{$electronicsExhibitor->id}/products", [
                'name' => 'Industrial Relay X24',
                'sku' => 'VC-RLY-24',
                'category' => 'electronics',
                'description' => 'Sealed industrial power relay.',
                'attributes' => [
                    'voltage' => '24V',
                    'pins' => 12,
                    'ip_rating' => 'IP67',
                    'certifications' => ['CE', 'UL'],
                ],
            ]);

        $electronicsRes
            ->assertCreated()
            ->assertJsonPath('data.event_id', $event->id)
            ->assertJsonPath('data.exhibitor_id', $electronicsExhibitor->id)
            ->assertJsonPath('data.category', 'electronics')
            ->assertJsonPath('data.attributes.voltage', '24V')
            ->assertJsonPath('data.attributes.pins', 12)
            ->assertJsonPath('data.attributes.ip_rating', 'IP67')
            ->assertJsonPath('data.attributes.certifications', ['CE', 'UL'])
            ->assertJsonPath('data.is_active', true);

        // 2. Textile product with completely different garment attributes.
        $textileRes = $this->withToken($this->issueJwt(UserRole::Exhibitor, $textileOwnerId, $event->id))
            ->postJson("/api/v1/exhibitors/{$textileExhibitor->id}/products", [
                'name' => 'Organic Twill Jacket',
                'sku' => 'AL-TWL-01',
                'category' => 'textile',
                'attributes' => [
                    'fabric' => '100% Cotton',
                    'gsm' => 280,
                    'sizes' => ['S', 'M', 'L', 'XL'],
                    'washable' => true,
                ],
            ]);

        $textileRes
            ->assertCreated()
            ->assertJsonPath('data.category', 'textile')
            ->assertJsonPath('data.attributes.fabric', '100% Cotton')
            ->assertJsonPath('data.attributes.sizes', ['S', 'M', 'L', 'XL'])
            ->assertJsonPath('data.attributes.washable', true);

        // Verify required compound indexes exist on MongoDB `products` collection.
        $indexNames = [];
        foreach (app(MongoCatalogClient::class)->productsCollection()->listIndexes() as $index) {
            $indexNames[] = $index->getName();
        }
        $this->assertContains('idx_products_event_exhibitor', $indexNames);
        $this->assertContains('idx_products_event_category', $indexNames);
    }

    public function test_products_are_strictly_isolated_across_events_for_public_and_external_api(): void
    {
        $eventA = Event::factory()->published()->create(['slug' => 'expo-alpha']);
        $eventB = Event::factory()->published()->create(['slug' => 'expo-beta']);

        $exhibitorA1 = Exhibitor::factory()->approved()->create(['event_id' => $eventA->id]);
        $exhibitorA2 = Exhibitor::factory()->approved()->create(['event_id' => $eventA->id]);
        $exhibitorB = Exhibitor::factory()->approved()->create(['event_id' => $eventB->id]);

        $adminJwt = $this->issueJwt(UserRole::SuperAdmin);

        // Seed Event A: 2 active products (different categories & exhibitors) + 1 inactive product.
        $prodA1 = $this->withToken($adminJwt)
            ->postJson("/api/v1/exhibitors/{$exhibitorA1->id}/products", [
                'name' => 'Alpha Sensor',
                'category' => 'electronics',
                'attributes' => ['voltage' => '5V'],
            ])
            ->assertCreated()
            ->json('data.id');

        $prodA2 = $this->withToken($adminJwt)
            ->postJson("/api/v1/exhibitors/{$exhibitorA2->id}/products", [
                'name' => 'Alpha Fabric Roll',
                'category' => 'textile',
                'attributes' => ['fabric' => 'Linen'],
            ])
            ->assertCreated()
            ->json('data.id');

        $this->withToken($adminJwt)
            ->postJson("/api/v1/exhibitors/{$exhibitorA1->id}/products", [
                'name' => 'Hidden Draft Product',
                'category' => 'electronics',
                'is_active' => false,
            ])
            ->assertCreated();

        // Seed Event B: 1 active product in same category (`electronics`).
        $prodB = $this->withToken($adminJwt)
            ->postJson("/api/v1/exhibitors/{$exhibitorB->id}/products", [
                'name' => 'Beta Controller',
                'category' => 'electronics',
                'attributes' => ['voltage' => '48V'],
            ])
            ->assertCreated()
            ->json('data.id');

        // Public portal for Event A returns only Event A's 2 active products.
        $publicA = $this->getJson('/api/v1/events/expo-alpha/products')->assertOk();
        $idsA = collect($publicA->json('data'))->pluck('id')->all();
        $this->assertCount(2, $idsA);
        $this->assertContains($prodA1, $idsA);
        $this->assertContains($prodA2, $idsA);
        $this->assertNotContains($prodB, $idsA);

        // Public portal filters by category and exhibitor_id cleanly.
        $filteredByCategory = $this->getJson('/api/v1/events/expo-alpha/products?category=electronics')->assertOk();
        $this->assertCount(1, $filteredByCategory->json('data'));
        $this->assertSame($prodA1, $filteredByCategory->json('data.0.id'));

        $filteredByExhibitor = $this->getJson("/api/v1/events/expo-alpha/products?exhibitor_id={$exhibitorA2->id}")
            ->assertOk();
        $this->assertCount(1, $filteredByExhibitor->json('data'));
        $this->assertSame($prodA2, $filteredByExhibitor->json('data.0.id'));

        // Headless external API with Event A key returns ONLY Event A's products.
        $keyA = 'evt_live_'.bin2hex(random_bytes(16));
        EventApiKey::query()->create([
            'event_id' => $eventA->id,
            'name' => 'Event A Website',
            'key_prefix' => substr($keyA, 0, 16),
            'key_hash' => hash('sha256', $keyA),
            'is_active' => true,
        ]);

        $keyB = 'evt_live_'.bin2hex(random_bytes(16));
        EventApiKey::query()->create([
            'event_id' => $eventB->id,
            'name' => 'Event B Website',
            'key_prefix' => substr($keyB, 0, 16),
            'key_hash' => hash('sha256', $keyB),
            'is_active' => true,
        ]);

        $extA = $this->withHeader('X-Event-API-Key', $keyA)
            ->getJson('/api/v1/events/external/products?category=electronics')
            ->assertOk();
        $this->assertCount(1, $extA->json('data'));
        $this->assertSame($prodA1, $extA->json('data.0.id'));

        $extB = $this->withHeader('X-Event-API-Key', $keyB)
            ->getJson('/api/v1/events/external/products')
            ->assertOk();
        $this->assertCount(1, $extB->json('data'));
        $this->assertSame($prodB, $extB->json('data.0.id'));
    }

    public function test_rbac_prevents_unauthorized_exhibitors_and_allows_owner_update_and_delete(): void
    {
        $organizerId = Str::uuid()->toString();
        $ownerExhibitorId = Str::uuid()->toString();
        $otherExhibitorUserId = Str::uuid()->toString();

        $event = Event::factory()->published()->create(['organizer_id' => $organizerId]);
        $otherEvent = Event::factory()->published()->create();

        $exhibitor = Exhibitor::factory()->approved()->create([
            'event_id' => $event->id,
            'owner_user_id' => $ownerExhibitorId,
        ]);

        $ownerToken = $this->issueJwt(UserRole::Exhibitor, $ownerExhibitorId, $event->id);
        $intruderToken = $this->issueJwt(UserRole::Exhibitor, $otherExhibitorUserId, $event->id);
        $crossEventToken = $this->issueJwt(UserRole::Exhibitor, $ownerExhibitorId, $otherEvent->id);
        $visitorToken = $this->issueJwt(UserRole::Visitor);

        // Unauthenticated -> 401; Visitor -> 403; Intruder exhibitor -> 403; Cross-event -> 404 (RLS).
        $this->postJson("/api/v1/exhibitors/{$exhibitor->id}/products", [
            'name' => 'No Auth',
            'category' => 'food',
        ])->assertUnauthorized();

        $this->withToken($visitorToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/products", [
                'name' => 'Visitor Try',
                'category' => 'food',
            ])
            ->assertForbidden();

        $this->withToken($intruderToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/products", [
                'name' => 'Intruder Try',
                'category' => 'food',
            ])
            ->assertForbidden();

        $this->withToken($crossEventToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/products", [
                'name' => 'Cross Event Try',
                'category' => 'food',
            ])
            ->assertNotFound();

        // Owner creates product.
        $productId = (string) $this->withToken($ownerToken)
            ->postJson("/api/v1/exhibitors/{$exhibitor->id}/products", [
                'name' => 'Artisan Olive Oil',
                'category' => 'food',
                'attributes' => ['acidity' => '0.3%', 'volume_ml' => 500],
            ])
            ->assertCreated()
            ->json('data.id');

        // Intruder cannot PATCH or DELETE owner's product.
        $this->withToken($intruderToken)
            ->patchJson("/api/v1/exhibitors/{$exhibitor->id}/products/{$productId}", [
                'name' => 'Hijacked Name',
            ])
            ->assertForbidden();

        $this->withToken($intruderToken)
            ->deleteJson("/api/v1/exhibitors/{$exhibitor->id}/products/{$productId}")
            ->assertForbidden();

        // Owner updates product and flexible attributes.
        $this->withToken($ownerToken)
            ->patchJson("/api/v1/exhibitors/{$exhibitor->id}/products/{$productId}", [
                'name' => 'Cold-Pressed Olive Oil Reserve',
                'attributes' => ['acidity' => '0.2%', 'volume_ml' => 750, 'harvest' => 2026],
            ])
            ->assertOk()
            ->assertJsonPath('data.name', 'Cold-Pressed Olive Oil Reserve')
            ->assertJsonPath('data.attributes.volume_ml', 750)
            ->assertJsonPath('data.attributes.harvest', 2026);

        // Owning organizer deletes product -> 204, second delete -> 404.
        $organizerToken = $this->issueJwt(UserRole::Organizer, $organizerId, $event->id);
        $this->withToken($organizerToken)
            ->deleteJson("/api/v1/exhibitors/{$exhibitor->id}/products/{$productId}")
            ->assertNoContent();

        $this->withToken($organizerToken)
            ->deleteJson("/api/v1/exhibitors/{$exhibitor->id}/products/{$productId}")
            ->assertNotFound();
    }
}
