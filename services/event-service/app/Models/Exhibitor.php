<?php

declare(strict_types=1);

namespace App\Models;

use App\Enums\ExhibitorStatus;
use Carbon\CarbonImmutable;
use Database\Factories\ExhibitorFactory;
use Illuminate\Database\Eloquent\Concerns\HasUuids;
use Illuminate\Database\Eloquent\Factories\HasFactory;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\Relations\BelongsTo;
use Illuminate\Database\Eloquent\Relations\HasMany;

/**
 * @property string $id
 * @property string $event_id
 * @property string|null $owner_user_id
 * @property string $company_name
 * @property string|null $booth_number
 * @property string|null $description
 * @property string|null $website
 * @property ExhibitorStatus $status
 * @property CarbonImmutable|null $created_at
 * @property CarbonImmutable|null $updated_at
 * @property-read Event $event
 */
class Exhibitor extends Model
{
    /** @use HasFactory<ExhibitorFactory> */
    use HasFactory;

    use HasUuids;

    public $incrementing = false;

    protected $keyType = 'string';

    /** @var list<string> */
    protected $fillable = [
        'event_id',
        'owner_user_id',
        'company_name',
        'booth_number',
        'description',
        'website',
        'status',
    ];

    /**
     * @return array<string, string>
     */
    protected function casts(): array
    {
        return [
            'status' => ExhibitorStatus::class,
        ];
    }

    /**
     * @return BelongsTo<Event, $this>
     */
    public function event(): BelongsTo
    {
        return $this->belongsTo(Event::class);
    }

    /**
     * @return HasMany<ExhibitorStaff, $this>
     */
    public function staff(): HasMany
    {
        return $this->hasMany(ExhibitorStaff::class);
    }

    /**
     * @return HasMany<ExhibitorInvitee, $this>
     */
    public function invitees(): HasMany
    {
        return $this->hasMany(ExhibitorInvitee::class);
    }
}
