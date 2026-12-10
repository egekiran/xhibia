<?php

declare(strict_types=1);

namespace App\DTOs;

final readonly class ExhibitorImportResult
{
    /**
     * @param  list<array{row: int, email: string, reason: string}>  $errors
     */
    public function __construct(
        public int $totalRows,
        public int $created,
        public int $skipped,
        public int $failed,
        public array $errors,
    ) {}
}
