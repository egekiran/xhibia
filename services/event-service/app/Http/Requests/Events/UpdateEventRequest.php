<?php

declare(strict_types=1);

namespace App\Http\Requests\Events;

use App\Enums\EventStatus;
use App\Enums\EventType;
use App\Models\Event;
use Carbon\CarbonImmutable;
use Illuminate\Foundation\Http\FormRequest;
use Illuminate\Validation\Rule;
use Illuminate\Validation\Validator;

class UpdateEventRequest extends FormRequest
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
        $eventParam = $this->route('event');
        $eventId = $eventParam instanceof Event ? $eventParam->id : (is_string($eventParam) ? $eventParam : null);

        return [
            'organizer_id' => ['sometimes', 'uuid'],
            'title' => ['sometimes', 'string', 'max:255'],
            'slug' => [
                'sometimes',
                'string',
                'max:255',
                'alpha_dash',
                Rule::unique('events', 'slug')->ignore($eventId),
            ],
            'description' => ['sometimes', 'nullable', 'string'],
            'venue' => ['sometimes', 'string', 'max:255'],
            'starts_at' => ['sometimes', 'date'],
            'ends_at' => ['sometimes', 'date'],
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

    public function after(): array
    {
        return [
            function (Validator $validator): void {
                if ($validator->errors()->has('starts_at') || $validator->errors()->has('ends_at')) {
                    return;
                }

                $event = $this->route('event');
                if (! $event instanceof Event) {
                    return;
                }

                $startsAt = $this->filled('starts_at')
                    ? CarbonImmutable::parse((string) $this->input('starts_at'))
                    : $event->starts_at;

                $endsAt = $this->filled('ends_at')
                    ? CarbonImmutable::parse((string) $this->input('ends_at'))
                    : $event->ends_at;

                if ($endsAt->lessThanOrEqualTo($startsAt)) {
                    $validator->errors()->add('ends_at', 'The ends_at field must be a date after starts_at.');
                }
            },
        ];
    }
}
