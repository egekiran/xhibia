<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Enums\EventStatus;
use App\Enums\EventType;
use App\Models\Event;
use Carbon\CarbonImmutable;
use Illuminate\Database\Eloquent\Factories\Factory;
use Illuminate\Support\Str;

/**
 * @extends Factory<Event>
 */
class EventFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        $title = fake()->unique()->sentence(3);
        $startsAt = CarbonImmutable::now()->addDays(10);

        return [
            'organizer_id' => Str::uuid()->toString(),
            'title' => $title,
            'slug' => Str::slug($title).'-'.Str::lower(Str::random(6)),
            'description' => fake()->paragraph(),
            'venue' => fake()->city().' Expo Center',
            'starts_at' => $startsAt,
            'ends_at' => $startsAt->addDays(3),
            'status' => EventStatus::Draft,
            'event_type' => EventType::Exhibition,
            'settings' => EventType::Exhibition->defaultSettings(),
            'max_capacity' => null,
        ];
    }

    public function published(): static
    {
        return $this->state(fn (array $attributes): array => [
            'status' => EventStatus::Published,
        ]);
    }

    public function archived(): static
    {
        return $this->state(fn (array $attributes): array => [
            'status' => EventStatus::Archived,
        ]);
    }

    /**
     * @param  array<string, mixed>|null  $settingsOverrides
     */
    public function ofType(EventType $eventType, ?array $settingsOverrides = null): static
    {
        return $this->state(fn (array $attributes): array => [
            'event_type' => $eventType,
            'settings' => $eventType->resolveSettings($settingsOverrides),
        ]);
    }
}
