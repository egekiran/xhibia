<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Database\Schema\Blueprint;
use Illuminate\Support\Facades\Schema;

return new class extends Migration
{
    public function up(): void
    {
        Schema::table('exhibitors', function (Blueprint $table): void {
            $table->unsignedInteger('staff_quota')->default(5)->after('status');
            $table->unsignedInteger('invitee_quota')->default(10)->after('staff_quota');
        });

        Schema::table('exhibitor_staff', function (Blueprint $table): void {
            $table->string('title')->nullable()->change();
            $table->unique(['exhibitor_id', 'email'], 'exhibitor_staff_exhibitor_email_unique');
        });

        Schema::table('exhibitor_invitees', function (Blueprint $table): void {
            $table->string('title')->nullable()->after('company_name');
            $table->unique(['exhibitor_id', 'email'], 'exhibitor_invitees_exhibitor_email_unique');
        });
    }

    public function down(): void
    {
        Schema::table('exhibitor_invitees', function (Blueprint $table): void {
            $table->dropUnique('exhibitor_invitees_exhibitor_email_unique');
            $table->dropColumn('title');
        });

        Schema::table('exhibitor_staff', function (Blueprint $table): void {
            $table->dropUnique('exhibitor_staff_exhibitor_email_unique');
            $table->string('title')->nullable(false)->change();
        });

        Schema::table('exhibitors', function (Blueprint $table): void {
            $table->dropColumn(['staff_quota', 'invitee_quota']);
        });
    }
};
