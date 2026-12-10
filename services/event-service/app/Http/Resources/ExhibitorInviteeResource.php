<?php

declare(strict_types=1);

namespace App\Http\Resources;

use App\Models\ExhibitorInvitee;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

/**
 * @mixin ExhibitorInvitee
 */
class ExhibitorInviteeResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'id' => $this->id,
            'event_id' => $this->event_id,
            'exhibitor_id' => $this->exhibitor_id,
            'name' => $this->full_name,
            'full_name' => $this->full_name,
            'email' => $this->email,
            'company' => $this->company_name,
            'company_name' => $this->company_name,
            'title' => $this->title,
            'created_at' => $this->created_at?->toISOString(),
            'updated_at' => $this->updated_at?->toISOString(),
        ];
    }
}
