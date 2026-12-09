<?php

declare(strict_types=1);

namespace App\Actions\Events;

use App\Data\GeneratedEventApiKey;
use App\Enums\UserRole;
use App\Models\Event;
use App\Models\EventApiKey;
use App\Services\EventAuthorizationService;
use Illuminate\Support\Facades\DB;

final readonly class GenerateEventApiKeyAction
{
    private const string KEY_PREFIX = 'evt_live_';

    public function __construct(
        private EventAuthorizationService $authorization,
    ) {}

    public function execute(
        Event $event,
        string $name,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
    ): GeneratedEventApiKey {
        $this->authorization->assertCanManageEvent($event, $actorUserId, $actorRole, $jwtEventId);

        return DB::transaction(function () use ($event, $name): GeneratedEventApiKey {
            $plainTextKey = self::KEY_PREFIX.bin2hex(random_bytes(24));

            $apiKey = EventApiKey::query()->create([
                'event_id' => $event->id,
                'name' => trim($name),
                'key_prefix' => substr($plainTextKey, 0, 16),
                'key_hash' => hash('sha256', $plainTextKey),
                'is_active' => true,
            ]);

            return new GeneratedEventApiKey(
                apiKey: $apiKey,
                plainTextKey: $plainTextKey,
            );
        });
    }
}
