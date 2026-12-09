<?php

declare(strict_types=1);

namespace App\Repositories;

use App\Data\ProductDocument;
use App\Services\MongoCatalogClient;
use Carbon\CarbonImmutable;
use Illuminate\Pagination\LengthAwarePaginator;
use MongoDB\BSON\UTCDateTime;
use MongoDB\Model\BSONArray;
use MongoDB\Model\BSONDocument;
use MongoDB\Operation\FindOneAndUpdate;
use stdClass;

class ProductRepository
{
    public function __construct(
        private readonly MongoCatalogClient $mongo,
    ) {}

    public function create(ProductDocument $document): ProductDocument
    {
        $this->mongo->productsCollection()->insertOne([
            '_id' => $document->id,
            'event_id' => $document->eventId,
            'exhibitor_id' => $document->exhibitorId,
            'name' => $document->name,
            'sku' => $document->sku,
            'category' => $document->category,
            'description' => $document->description,
            'attributes' => $this->toBsonObject($document->attributes),
            'is_active' => $document->isActive,
            'created_at' => new UTCDateTime($document->createdAt->getTimestampMs()),
            'updated_at' => new UTCDateTime($document->updatedAt->getTimestampMs()),
        ]);

        return $document;
    }

    /**
     * @param  array<string, mixed>  $changes
     */
    public function updateScoped(
        string $eventId,
        string $exhibitorId,
        string $productId,
        array $changes,
    ): ?ProductDocument {
        $setFields = [];

        foreach (['name', 'sku', 'category', 'description', 'is_active'] as $field) {
            if (array_key_exists($field, $changes)) {
                $setFields[$field] = $changes[$field];
            }
        }

        if (array_key_exists('attributes', $changes) && is_array($changes['attributes'])) {
            $setFields['attributes'] = $this->toBsonObject($changes['attributes']);
        }

        $setFields['updated_at'] = new UTCDateTime(CarbonImmutable::now()->getTimestampMs());

        $updated = $this->mongo->productsCollection()->findOneAndUpdate(
            [
                '_id' => $productId,
                'event_id' => $eventId,
                'exhibitor_id' => $exhibitorId,
            ],
            ['$set' => $setFields],
            ['returnDocument' => FindOneAndUpdate::RETURN_DOCUMENT_AFTER],
        );

        if ($updated === null) {
            return null;
        }

        return $this->hydrate($updated);
    }

    public function deleteScoped(string $eventId, string $exhibitorId, string $productId): bool
    {
        $result = $this->mongo->productsCollection()->deleteOne([
            '_id' => $productId,
            'event_id' => $eventId,
            'exhibitor_id' => $exhibitorId,
        ]);

        return $result->getDeletedCount() > 0;
    }

    /**
     * @return LengthAwarePaginator<int, ProductDocument>
     */
    public function paginateActiveForEvent(
        string $eventId,
        ?string $exhibitorId = null,
        ?string $category = null,
        int $page = 1,
        int $perPage = 25,
    ): LengthAwarePaginator {
        $filter = [
            'event_id' => $eventId,
            'is_active' => true,
        ];

        if ($exhibitorId !== null && trim($exhibitorId) !== '') {
            $filter['exhibitor_id'] = trim($exhibitorId);
        }

        if ($category !== null && trim($category) !== '') {
            $filter['category'] = trim($category);
        }

        $collection = $this->mongo->productsCollection();
        $total = $collection->countDocuments($filter);
        $skip = max(0, ($page - 1) * $perPage);

        $cursor = $collection->find($filter, [
            'sort' => ['created_at' => -1],
            'skip' => $skip,
            'limit' => $perPage,
        ]);

        $items = [];
        foreach ($cursor as $raw) {
            $items[] = $this->hydrate($raw);
        }

        return new LengthAwarePaginator(
            items: $items,
            total: $total,
            perPage: $perPage,
            currentPage: $page,
            options: ['path' => request()->url(), 'query' => request()->query()],
        );
    }

    private function hydrate(array|object $raw): ProductDocument
    {
        /** @var array<string, mixed> $doc */
        $doc = $this->normalizeValue($raw);

        $attributes = is_array($doc['attributes'] ?? null) ? $doc['attributes'] : [];

        return new ProductDocument(
            id: (string) $doc['_id'],
            eventId: (string) $doc['event_id'],
            exhibitorId: (string) $doc['exhibitor_id'],
            name: (string) $doc['name'],
            sku: isset($doc['sku']) ? (string) $doc['sku'] : null,
            category: (string) $doc['category'],
            description: isset($doc['description']) ? (string) $doc['description'] : null,
            attributes: $attributes,
            isActive: (bool) ($doc['is_active'] ?? true),
            createdAt: $this->toCarbon($doc['created_at'] ?? null),
            updatedAt: $this->toCarbon($doc['updated_at'] ?? null),
        );
    }

    /**
     * @param  array<string, mixed>  $attributes
     */
    private function toBsonObject(array $attributes): array|stdClass
    {
        return $attributes === [] ? new stdClass : $attributes;
    }

    private function normalizeValue(mixed $value): mixed
    {
        if ($value instanceof UTCDateTime) {
            return $value;
        }

        if ($value instanceof BSONDocument || $value instanceof BSONArray) {
            $value = $value->getArrayCopy();
        } elseif ($value instanceof stdClass) {
            $value = (array) $value;
        }

        if (is_array($value)) {
            $normalized = [];
            foreach ($value as $k => $v) {
                $normalized[$k] = $this->normalizeValue($v);
            }

            return $normalized;
        }

        return $value;
    }

    private function toCarbon(mixed $value): CarbonImmutable
    {
        if ($value instanceof UTCDateTime) {
            return CarbonImmutable::instance($value->toDateTime())->utc();
        }

        if (is_string($value) && $value !== '') {
            return CarbonImmutable::parse($value)->utc();
        }

        return CarbonImmutable::now()->utc();
    }
}
