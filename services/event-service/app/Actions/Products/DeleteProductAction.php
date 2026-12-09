<?php

declare(strict_types=1);

namespace App\Actions\Products;

use App\Enums\UserRole;
use App\Models\Exhibitor;
use App\Repositories\ProductRepository;
use App\Services\EventAuthorizationService;
use Symfony\Component\HttpKernel\Exception\NotFoundHttpException;

final readonly class DeleteProductAction
{
    public function __construct(
        private EventAuthorizationService $authorization,
        private ProductRepository $products,
    ) {}

    public function execute(
        string $exhibitorId,
        string $productId,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
    ): void {
        $exhibitor = Exhibitor::query()
            ->with('event')
            ->findOrFail($exhibitorId);

        $this->authorization->assertCanManageExhibitorCatalog($exhibitor, $actorUserId, $actorRole, $jwtEventId);

        $deleted = $this->products->deleteScoped(
            eventId: $exhibitor->event_id,
            exhibitorId: $exhibitor->id,
            productId: $productId,
        );

        if (! $deleted) {
            throw new NotFoundHttpException('Product not found.');
        }
    }
}
