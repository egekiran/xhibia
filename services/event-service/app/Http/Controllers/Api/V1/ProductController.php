<?php

declare(strict_types=1);

namespace App\Http\Controllers\Api\V1;

use App\Actions\Products\CreateProductAction;
use App\Actions\Products\DeleteProductAction;
use App\Actions\Products\UpdateProductAction;
use App\Enums\UserRole;
use App\Http\Controllers\Controller;
use App\Http\Requests\Products\CreateProductRequest;
use App\Http\Requests\Products\UpdateProductRequest;
use App\Http\Resources\ProductResource;
use App\Repositories\ProductRepository;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\AnonymousResourceCollection;
use Symfony\Component\HttpFoundation\Response;

class ProductController extends Controller
{
    public function store(
        CreateProductRequest $request,
        string $exhibitor,
        CreateProductAction $action,
    ): JsonResponse {
        $product = $action->execute(
            exhibitorId: $exhibitor,
            data: $request->validated(),
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return (new ProductResource($product))
            ->response()
            ->setStatusCode(Response::HTTP_CREATED);
    }

    public function update(
        UpdateProductRequest $request,
        string $exhibitor,
        string $productId,
        UpdateProductAction $action,
    ): ProductResource {
        $product = $action->execute(
            exhibitorId: $exhibitor,
            productId: $productId,
            data: $request->validated(),
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return new ProductResource($product);
    }

    public function destroy(
        Request $request,
        string $exhibitor,
        string $productId,
        DeleteProductAction $action,
    ): JsonResponse {
        $action->execute(
            exhibitorId: $exhibitor,
            productId: $productId,
            actorUserId: (string) $request->attributes->get('auth_user_id'),
            actorRole: UserRole::from((string) $request->attributes->get('auth_role')),
            jwtEventId: $this->nullableString($request->attributes->get('auth_event_id')),
        );

        return response()->json(null, Response::HTTP_NO_CONTENT);
    }

    public function publicIndex(Request $request, ProductRepository $products): AnonymousResourceCollection
    {
        $eventId = (string) $request->attributes->get('current_event_id');
        $perPage = min(100, max(1, (int) $request->integer('per_page', 25)));
        $page = max(1, (int) $request->integer('page', 1));

        $paginator = $products->paginateActiveForEvent(
            eventId: $eventId,
            exhibitorId: $this->nullableString($request->query('exhibitor_id')),
            category: $this->nullableString($request->query('category')),
            page: $page,
            perPage: $perPage,
        );

        return ProductResource::collection($paginator);
    }

    public function externalIndex(Request $request, ProductRepository $products): AnonymousResourceCollection
    {
        $eventId = (string) $request->attributes->get('current_event_id');
        $perPage = min(100, max(1, (int) $request->integer('per_page', 50)));
        $page = max(1, (int) $request->integer('page', 1));

        $paginator = $products->paginateActiveForEvent(
            eventId: $eventId,
            exhibitorId: null,
            category: $this->nullableString($request->query('category')),
            page: $page,
            perPage: $perPage,
        );

        return ProductResource::collection($paginator);
    }

    private function nullableString(mixed $value): ?string
    {
        return is_string($value) && trim($value) !== '' ? trim($value) : null;
    }
}
