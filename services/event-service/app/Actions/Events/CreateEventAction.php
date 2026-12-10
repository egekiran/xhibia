<?php

declare(strict_types=1);

namespace App\Actions\Events;

use App\Enums\EventStatus;
use App\Enums\EventType;
use App\Models\Event;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final readonly class CreateEventAction
{
    /**
     * @param  array<string, mixed>  $data
     */
    public function execute(array $data): Event
    {
        return DB::transaction(function () use ($data): Event {
            $title = trim((string) $data['title']);
            $slug = isset($data['slug']) && is_string($data['slug']) && trim($data['slug']) !== ''
                ? Str::slug($data['slug'])
                : $this->generateUniqueSlug($title);

            $eventType = isset($data['event_type'])
                ? EventType::from((string) $data['event_type'])
                : EventType::Exhibition;

            $settingsOverrides = isset($data['settings']) && is_array($data['settings'])
                ? $data['settings']
                : null;

            return Event::query()->create([
                'organizer_id' => (string) $data['organizer_id'],
                'title' => $title,
                'slug' => $slug,
                'description' => isset($data['description']) ? (string) $data['description'] : null,
                'venue' => trim((string) $data['venue']),
                'starts_at' => $data['starts_at'],
                'ends_at' => $data['ends_at'],
                'status' => isset($data['status'])
                    ? EventStatus::from((string) $data['status'])
                    : EventStatus::Draft,
                'event_type' => $eventType,
                'settings' => $eventType->resolveSettings($settingsOverrides),
                'max_capacity' => isset($data['max_capacity']) ? (int) $data['max_capacity'] : null,
            ]);
        });
    }

    private function generateUniqueSlug(string $title): string
    {
        $base = Str::slug($title);
        $base = $base !== '' ? $base : 'event';
        $slug = $base;

        while (Event::query()->where('slug', $slug)->exists()) {
            $slug = $base.'-'.Str::lower(Str::random(6));
        }

        return $slug;
    }
}
