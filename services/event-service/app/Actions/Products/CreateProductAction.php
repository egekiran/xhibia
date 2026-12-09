<?php

declare(strict_types=1);

namespace App\Actions\Products;

use App\Data\ProductDocument;
use App\Enums\UserRole;
use App\Models\Exhibitor;
use App\Repositories\ProductRepository;
use App\Services\EventAuthorizationService;
use Carbon\CarbonImmutable;
use Illuminate\Support\Str;

final readonly class CreateProductAction
{
    public function __construct(
        private EventAuthorizationService $authorization,
        private ProductRepository $products,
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
    ): ProductDocument {
        $exhibitor = Exhibitor::query()
            ->with('event')
            ->findOrFail($exhibitorId);

        $this->authorization->assertCanManageExhibitorCatalog($exhibitor, $actorUserId, $actorRole, $jwtEventId);

        $now = CarbonImmutable::now()->utc();
        /** @var array<string, mixed> $attributes */
        $attributes = isset($data['attributes']) && is_array($data['attributes']) ? $data['attributes'] : [];

        $document = new ProductDocument(
            id: Str::uuid()->toString(),
            eventId: $exhibitor->event_id,
            exhibitorId: $exhibitor->id,
            name: trim((string) $data['name']),
            sku: isset($data['sku']) && $data['sku'] !== null ? trim((string) $data['sku']) : null,
            category: trim((string) $data['category']),
            description: isset($data['description']) && $data['description'] !== null
                ? (string) $data['description']
                : null,
            attributes: $attributes,
            isActive: array_key_exists('is_active', $data) ? (bool) $data['is_active'] : true,
            createdAt: $now,
            updatedAt: $now,
        );

        return $this->products->create($document);
    }
}
