<?php

declare(strict_types=1);

namespace App\Http\Resources;

use App\Data\ProductDocument;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;
use stdClass;

/**
 * @property-read ProductDocument $resource
 */
class ProductResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->resource->id,
            'event_id' => $this->resource->eventId,
            'exhibitor_id' => $this->resource->exhibitorId,
            'name' => $this->resource->name,
            'sku' => $this->resource->sku,
            'category' => $this->resource->category,
            'description' => $this->resource->description,
            'attributes' => $this->resource->attributes === [] ? new stdClass : $this->resource->attributes,
            'is_active' => $this->resource->isActive,
            'created_at' => $this->resource->createdAt->toISOString(),
            'updated_at' => $this->resource->updatedAt->toISOString(),
        ];
    }
}
