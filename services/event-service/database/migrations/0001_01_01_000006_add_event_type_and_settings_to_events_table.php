<?php

declare(strict_types=1);

use App\Enums\EventType;
use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('events', function (Blueprint $table): void {
            $table->string('event_type')
                ->default(EventType::Exhibition->value)
                ->index()
                ->after('status');
            $table->jsonb('settings')
                ->nullable()
                ->after('event_type');
        });
    }

    public function down(): void
    {
        Schema::table('events', function (Blueprint $table): void {
            $table->dropIndex(['event_type']);
            $table->dropColumn(['event_type', 'settings']);
        });
    }
};
