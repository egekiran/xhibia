<?php

declare(strict_types=1);

namespace App\Actions\Products;

use App\Data\ProductDocument;
use App\Enums\UserRole;
use App\Models\Exhibitor;
use App\Repositories\ProductRepository;
use App\Services\EventAuthorizationService;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final readonly class UpdateProductAction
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
        string $productId,
        array $data,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
    ): ProductDocument {
        $exhibitor = Exhibitor::query()
            ->with('event')
            ->findOrFail($exhibitorId);

        $this->authorization->assertCanManageExhibitorCatalog($exhibitor, $actorUserId, $actorRole, $jwtEventId);

        $changes = [];

        if (array_key_exists('name', $data)) {
            $changes['name'] = trim((string) $data['name']);
        }
        if (array_key_exists('sku', $data)) {
            $changes['sku'] = $data['sku'] !== null ? trim((string) $data['sku']) : null;
        }
        if (array_key_exists('category', $data)) {
            $changes['category'] = trim((string) $data['category']);
        }
        if (array_key_exists('description', $data)) {
            $changes['description'] = $data['description'] !== null ? (string) $data['description'] : null;
        }
        if (array_key_exists('attributes', $data) && is_array($data['attributes'])) {
            $changes['attributes'] = $data['attributes'];
        }
        if (array_key_exists('is_active', $data)) {
            $changes['is_active'] = (bool) $data['is_active'];
        }

        $updated = $this->products->updateScoped(
            eventId: $exhibitor->event_id,
            exhibitorId: $exhibitor->id,
            productId: $productId,
            changes: $changes,
        );

        if ($updated === null) {
            throw new NotFoundHttpException('Product not found.');
        }

        return $updated;
    }
}
