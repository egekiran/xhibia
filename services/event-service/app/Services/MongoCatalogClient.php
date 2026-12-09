<?php

declare(strict_types=1);

namespace App\Services;

use MongoDB\Client;
use MongoDB\Collection;
use MongoDB\Database;
use RuntimeException;
use Throwable;

class MongoCatalogClient
{
    private const string PRODUCTS_COLLECTION = 'products';

    private ?Client $client = null;

    private bool $indexesEnsured = false;

    public function database(): Database
    {
        $databaseName = (string) config('database.connections.mongodb.database', 'xhibia_catalog');
        if (trim($databaseName) === '') {
            throw new RuntimeException('MONGODB_DATABASE is not configured.');
        }

        return $this->client()->selectDatabase($databaseName);
    }

    public function productsCollection(): Collection
    {
        $collection = $this->database()->selectCollection(self::PRODUCTS_COLLECTION);
        if (! $this->indexesEnsured) {
            $this->ensureIndexes($collection);
        }

        return $collection;
    }

    public function ensureIndexes(?Collection $collection = null): void
    {
        $target = $collection ?? $this->database()->selectCollection(self::PRODUCTS_COLLECTION);

        $target->createIndexes([
            [
                'key' => ['event_id' => 1, 'exhibitor_id' => 1],
                'name' => 'idx_products_event_exhibitor',
            ],
            [
                'key' => ['event_id' => 1, 'category' => 1],
                'name' => 'idx_products_event_category',
            ],
            [
                'key' => ['event_id' => 1, 'is_active' => 1, 'created_at' => -1],
                'name' => 'idx_products_event_active_created',
            ],
        ]);

        $this->indexesEnsured = true;
    }

    public function ping(): bool
    {
        try {
            $this->database()->command(['ping' => 1]);

            return true;
        } catch (Throwable) {
            return false;
        }
    }

    public function reset(): void
    {
        $this->client = null;
        $this->indexesEnsured = false;
    }

    private function client(): Client
    {
        if ($this->client !== null) {
            return $this->client;
        }

        $uri = (string) config('database.connections.mongodb.uri', '');
        if (trim($uri) === '') {
            throw new RuntimeException('MONGODB_URI is not configured.');
        }

        $connectTimeoutMs = max(500, (int) config('database.connections.mongodb.connect_timeout_ms', 3000));
        $selectionTimeoutMs = max(500, (int) config('database.connections.mongodb.server_selection_timeout_ms', 3000));

        $this->client = new Client($uri, [
            'connectTimeoutMS' => $connectTimeoutMs,
            'serverSelectionTimeoutMS' => $selectionTimeoutMs,
        ]);

        return $this->client;
    }
}
