<?php

declare(strict_types=1);

namespace Database\Factories;

use App\Enums\ExhibitorStatus;
use App\Models\Event;
use App\Models\Exhibitor;
use Illuminate\Database\Eloquent\Factories\Factory;

/**
 * @extends Factory<Exhibitor>
 */
class ExhibitorFactory extends Factory
{
    /**
     * @return array<string, mixed>
     */
    public function definition(): array
    {
        return [
            'event_id' => Event::factory(),
            'owner_user_id' => null,
            'company_name' => fake()->company(),
            'booth_number' => strtoupper(fake()->bothify('?##')),
            'description' => fake()->sentence(10),
            'website' => fake()->url(),
            'status' => ExhibitorStatus::Pending,
        ];
    }

    public function approved(): static
    {
        return $this->state(fn (array $attributes): array => [
            'status' => ExhibitorStatus::Approved,
        ]);
    }

    public function rejected(): static
    {
        return $this->state(fn (array $attributes): array => [
            'status' => ExhibitorStatus::Rejected,
        ]);
    }
}
