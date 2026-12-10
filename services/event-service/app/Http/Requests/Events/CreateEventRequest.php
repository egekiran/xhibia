<?php

declare(strict_types=1);

namespace App\Http\Requests\Events;

use App\Enums\EventStatus;
use App\Enums\EventType;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Rule;

class CreateEventRequest extends FormRequest
{
    public function authorize(): bool
    {
        return true;
    }

    /**
     * @return array<string, mixed>
     */
    public function rules(): array
    {
        return [
            'organizer_id' => ['required', 'uuid'],
            'title' => ['required', 'string', 'max:255'],
            'slug' => ['sometimes', 'nullable', 'string', 'max:255', 'alpha_dash', 'unique:events,slug'],
            'description' => ['sometimes', 'nullable', 'string'],
            'venue' => ['required', 'string', 'max:255'],
            'starts_at' => ['required', 'date'],
            'ends_at' => ['required', 'date', 'after:starts_at'],
            'status' => ['sometimes', 'string', Rule::enum(EventStatus::class)],
            'event_type' => ['sometimes', 'string', Rule::enum(EventType::class)],
            'settings' => ['sometimes', 'array'],
            'settings.has_exhibitors' => ['sometimes', 'boolean'],
            'settings.requires_badge_printing' => ['sometimes', 'boolean'],
            'settings.allow_walk_in_sales' => ['sometimes', 'boolean'],
            'settings.collect_company_info' => ['sometimes', 'boolean'],
            'max_capacity' => ['sometimes', 'nullable', 'integer', 'min:1'],
        ];
    }
}
