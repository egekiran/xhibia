<?php

declare(strict_types=1);

namespace App\Http\Resources;

use App\Models\Exhibitor;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

/**
 * @mixin Exhibitor
 */
class ExhibitorResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'event_id' => $this->event_id,
            'owner_user_id' => $this->owner_user_id,
            'company_name' => $this->company_name,
            'booth_number' => $this->booth_number,
            'description' => $this->description,
            'website' => $this->website,
            'status' => $this->status->value,
            'created_at' => $this->created_at?->toISOString(),
            'updated_at' => $this->updated_at?->toISOString(),
        ];
    }
}
