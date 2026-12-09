<?php

declare(strict_types=1);

namespace App\Models;

use App\Enums\EventStatus;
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
}
