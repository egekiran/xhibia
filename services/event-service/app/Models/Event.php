<?php

declare(strict_types=1);

namespace App\Models;

use App\Enums\EventStatus;
use App\Enums\EventType;
use Carbon\CarbonImmutable;
use Database\Factories\EventFactory;
use Illuminate\Database\Eloquent\Concerns\HasUuids;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\HasMany;

/**
 * @property string $id
 * @property string $organizer_id
 * @property string $title
 * @property string $slug
 * @property string|null $description
 * @property string $venue
 * @property CarbonImmutable $starts_at
 * @property CarbonImmutable $ends_at
 * @property EventStatus $status
 * @property EventType $event_type
 * @property array<string, bool>|null $settings
 * @property int|null $max_capacity
 * @property CarbonImmutable|null $created_at
 * @property CarbonImmutable|null $updated_at
 */
class Event extends Model
{
    /** @use HasFactory<EventFactory> */
    use HasFactory;

    use HasUuids;

    public $incrementing = false;

    protected $keyType = 'string';

    /** @var array<string, mixed> */
    protected $attributes = [
        'event_type' => EventType::Exhibition->value,
    ];

    /** @var list<string> */
    protected $fillable = [
        'organizer_id',
        'title',
        'slug',
        'description',
        'venue',
        'starts_at',
        'ends_at',
        'status',
        'event_type',
        'settings',
        'max_capacity',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'starts_at' => 'immutable_datetime',
            'ends_at' => 'immutable_datetime',
            'status' => EventStatus::class,
            'event_type' => EventType::class,
            'settings' => 'array',
            'max_capacity' => 'integer',
        ];
    }

    /**
     * @return HasMany<EventApiKey, $this>
     */
    public function apiKeys(): HasMany
    {
        return $this->hasMany(EventApiKey::class);
    }

    /**
     * @return HasMany<Exhibitor, $this>
     */
    public function exhibitors(): HasMany
    {
        return $this->hasMany(Exhibitor::class);
    }

    public function isPublished(): bool
    {
        return $this->status === EventStatus::Published;
    }

    /**
     * @return array{
     *     has_exhibitors: bool,
     *     requires_badge_printing: bool,
     *     allow_walk_in_sales: bool,
     *     collect_company_info: bool,
     * }
     */
    public function resolvedSettings(): array
    {
        $eventType = $this->event_type ?? EventType::Exhibition;

        return $eventType->resolveSettings(is_array($this->settings) ? $this->settings : null);
    }
}
