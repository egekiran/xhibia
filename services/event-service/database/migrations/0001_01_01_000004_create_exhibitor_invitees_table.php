<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::create('exhibitor_invitees', function (Blueprint $table): void {
            $table->uuid('id')->primary();
            $table->foreignUuid('event_id')->constrained('events')->cascadeOnDelete();
            $table->foreignUuid('exhibitor_id')->constrained('exhibitors')->cascadeOnDelete();
            $table->string('full_name');
            $table->string('email');
            $table->string('company_name')->nullable();
            $table->timestamps();

            $table->index(['event_id', 'exhibitor_id']);
        });
    }

    public function down(): void
    {
        Schema::dropIfExists('exhibitor_invitees');
    }
};
