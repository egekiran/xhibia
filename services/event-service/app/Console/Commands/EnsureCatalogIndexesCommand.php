<?php

declare(strict_types=1);

namespace App\Console\Commands;

use App\Services\MongoCatalogClient;
use Illuminate\Console\Command;

class EnsureCatalogIndexesCommand extends Command
{
    protected $signature = 'catalog:ensure-indexes';

    protected $description = 'Ensure required MongoDB compound indexes exist on the products collection';

    public function handle(MongoCatalogClient $mongoCatalog): int
    {
        $mongoCatalog->ensureIndexes();
        $this->info('MongoDB catalog indexes ensured successfully.');

        return self::SUCCESS;
    }
}
