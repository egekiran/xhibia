<?php

declare(strict_types=1);

namespace App\Http\Resources;

use App\Data\GeneratedEventApiKey;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

/**
 * @property-read GeneratedEventApiKey $resource
 */
class EventApiKeyCreatedResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        $apiKey = $this->resource->apiKey;

        return [
            'id' => $apiKey->id,
            'event_id' => $apiKey->event_id,
            'name' => $apiKey->name,
            'key_prefix' => $apiKey->key_prefix,
            'api_key' => $this->resource->plainTextKey,
            'is_active' => $apiKey->is_active,
            'created_at' => $apiKey->created_at?->toISOString(),
        ];
    }
}
