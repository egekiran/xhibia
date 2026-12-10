<?php

declare(strict_types=1);

namespace App\Http\Resources;

use App\DTOs\ExhibitorImportResult;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

/**
 * @property ExhibitorImportResult $resource
 */
class ExhibitorImportResultResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'total_rows' => $this->resource->totalRows,
            'created' => $this->resource->created,
            'skipped' => $this->resource->skipped,
            'failed' => $this->resource->failed,
            'errors' => $this->resource->errors,
        ];
    }
}
