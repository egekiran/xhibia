<?php

declare(strict_types=1);

use App\Enums\ExhibitorStatus;
use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('exhibitors', function (Blueprint $table): void {
            $table->uuid('id')->primary();
            $table->foreignUuid('event_id')->constrained('events')->cascadeOnDelete();
            $table->uuid('owner_user_id')->nullable()->index();
            $table->string('company_name');
            $table->string('booth_number')->nullable();
            $table->text('description')->nullable();
            $table->string('website')->nullable();
            $table->string('status')->default(ExhibitorStatus::Pending->value)->index();
            $table->timestamps();

            $table->index(['event_id', 'status']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('exhibitors');
    }
};
