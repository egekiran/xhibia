<?php

declare(strict_types=1);

namespace App\Http\Resources;

use App\Data\AuthTokens;
use Illuminate\Http\Request;
use Illuminate\Http\Resources\Json\JsonResource;

/**
 * @property-read AuthTokens $resource
 */
class AuthTokenResource extends JsonResource
{
    /**
     * @return array<string, mixed>
     */
    public function toArray(Request $request): array
    {
        return [
            'token_type' => 'Bearer',
            'access_token' => $this->resource->accessToken,
            'expires_in' => $this->resource->expiresIn,
            'refresh_token' => $this->resource->refreshToken,
            'user' => new UserResource($this->resource->user),
        ];
    }
}
