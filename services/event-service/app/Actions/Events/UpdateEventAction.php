<?php

declare(strict_types=1);

namespace App\Actions\Events;

use App\Enums\EventStatus;
use App\Enums\EventType;
use App\Enums\UserRole;
use App\Models\Event;
use App\Services\EventAuthorizationService;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;

final readonly class UpdateEventAction
{
    public function __construct(
        private EventAuthorizationService $authorization,
    ) {}

    /**
     * @param  array<string, mixed>  $data
     */
    public function execute(
        Event $event,
        array $data,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
    ): Event {
        $this->authorization->assertCanManageEvent($event, $actorUserId, $actorRole, $jwtEventId);

        return DB::transaction(function () use ($event, $data, $actorRole): Event {
            $attributes = [];

            if (array_key_exists('title', $data)) {
                $attributes['title'] = trim((string) $data['title']);
            }

            if (array_key_exists('slug', $data)) {
                $attributes['slug'] = Str::slug((string) $data['slug']);
            }

            if (array_key_exists('description', $data)) {
                $attributes['description'] = $data['description'] !== null ? (string) $data['description'] : null;
            }

            if (array_key_exists('venue', $data)) {
                $attributes['venue'] = trim((string) $data['venue']);
            }

            if (array_key_exists('starts_at', $data)) {
                $attributes['starts_at'] = $data['starts_at'];
            }

            if (array_key_exists('ends_at', $data)) {
                $attributes['ends_at'] = $data['ends_at'];
            }

            if (array_key_exists('status', $data)) {
                $attributes['status'] = EventStatus::from((string) $data['status']);
            }

            if (array_key_exists('event_type', $data)) {
                $eventType = EventType::from((string) $data['event_type']);
                $overrides = isset($data['settings']) && is_array($data['settings'])
                    ? $data['settings']
                    : null;

                $attributes['event_type'] = $eventType;
                $attributes['settings'] = $eventType->resolveSettings($overrides);
            } elseif (array_key_exists('settings', $data) && is_array($data['settings'])) {
                $eventType = $event->event_type ?? EventType::Exhibition;
                $attributes['settings'] = $eventType->resolveSettings(
                    array_merge($event->resolvedSettings(), $data['settings'])
                );
            }

            if (array_key_exists('max_capacity', $data)) {
                $attributes['max_capacity'] = $data['max_capacity'] !== null ? (int) $data['max_capacity'] : null;
            }

            if ($actorRole === UserRole::SuperAdmin && array_key_exists('organizer_id', $data)) {
                $attributes['organizer_id'] = (string) $data['organizer_id'];
            }

            $event->fill($attributes)->save();

            return $event->refresh();
        });
    }
}
