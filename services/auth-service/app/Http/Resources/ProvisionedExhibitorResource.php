<?php

declare(strict_types=1);

namespace App\Http\Resources;

use App\DTOs\ProvisionedExhibitorData;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

/**
 * @property ProvisionedExhibitorData $resource
 */
class ProvisionedExhibitorResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        $payload = [
            'user_id' => $this->resource->userId,
            'email' => $this->resource->email,
            'created' => $this->resource->created,
        ];

        if ($this->resource->created && $this->resource->temporaryPassword !== null) {
            $payload['temporary_password'] = $this->resource->temporaryPassword;
        }

        return $payload;
    }
}
