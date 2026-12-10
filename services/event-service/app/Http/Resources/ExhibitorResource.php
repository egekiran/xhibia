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
        $staffCount = $this->resource->getAttribute('staff_count');
        $inviteeCount = $this->resource->getAttribute('invitees_count');

        return [
            'id' => $this->id,
            'event_id' => $this->event_id,
            'owner_user_id' => $this->owner_user_id,
            'company_name' => $this->company_name,
            'booth_number' => $this->booth_number,
            'description' => $this->description,
            'website' => $this->website,
            'status' => $this->status->value,
            'staff_quota' => (int) ($this->staff_quota ?? Exhibitor::DEFAULT_STAFF_QUOTA),
            'invitee_quota' => (int) ($this->invitee_quota ?? Exhibitor::DEFAULT_INVITEE_QUOTA),
            'staff_count' => $staffCount !== null ? (int) $staffCount : $this->staff()->count(),
            'invitee_count' => $inviteeCount !== null ? (int) $inviteeCount : $this->invitees()->count(),
            'created_at' => $this->created_at?->toISOString(),
            'updated_at' => $this->updated_at?->toISOString(),
        ];
    }
}
