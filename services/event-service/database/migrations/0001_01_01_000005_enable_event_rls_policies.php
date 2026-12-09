<?php

declare(strict_types=1);

use Illuminate\Database\Migrations\Migration;
use Illuminate\Support\Facades\DB;

return new class extends Migration
{
    /** @var list<string> */
    private const array RLS_TABLES = [
        'exhibitors',
        'exhibitor_staff',
        'exhibitor_invitees',
    ];

    public function up(): void
    {
        if (DB::getDriverName() !== 'pgsql') {
            return;
        }

        $rlsRole = $this->rlsRoleName();

        // Create a dedicated non-superuser, NOBYPASSRLS role so PostgreSQL genuinely
        // enforces Row-Level Security even when migrations run under a superuser account.
        DB::unprepared(<<<SQL
            DO \$\$
            BEGIN
                IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '{$rlsRole}') THEN
                    CREATE ROLE "{$rlsRole}" NOLOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOBYPASSRLS;
                END IF;
            END
            \$\$;
        SQL);

        DB::unprepared(<<<SQL
            GRANT USAGE ON SCHEMA public TO "{$rlsRole}";
            GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE
                events,
                event_api_keys,
                exhibitors,
                exhibitor_staff,
                exhibitor_invitees
            TO "{$rlsRole}";
        SQL);

        foreach (self::RLS_TABLES as $table) {
            $policyName = "{$table}_event_isolation";

            DB::unprepared(<<<SQL
                ALTER TABLE "{$table}" ENABLE ROW LEVEL SECURITY;
                ALTER TABLE "{$table}" FORCE ROW LEVEL SECURITY;
                DROP POLICY IF EXISTS "{$policyName}" ON "{$table}";
                CREATE POLICY "{$policyName}" ON "{$table}"
                    AS PERMISSIVE
                    FOR ALL
                    TO PUBLIC
                    USING (event_id = NULLIF(current_setting('app.current_event_id', true), '')::uuid)
                    WITH CHECK (event_id = NULLIF(current_setting('app.current_event_id', true), '')::uuid);
            SQL);
        }
    }

    public function down(): void
    {
        if (DB::getDriverName() !== 'pgsql') {
            return;
        }

        foreach (self::RLS_TABLES as $table) {
            $policyName = "{$table}_event_isolation";

            DB::unprepared(<<<SQL
                DROP POLICY IF EXISTS "{$policyName}" ON "{$table}";
                ALTER TABLE "{$table}" NO FORCE ROW LEVEL SECURITY;
                ALTER TABLE "{$table}" DISABLE ROW LEVEL SECURITY;
            SQL);
        }
    }

    private function rlsRoleName(): string
    {
        $role = (string) config('database.connections.pgsql.rls_role', 'xhibia_event_app');

        if (! preg_match('/^[a-z_][a-z0-9_]*$/', $role)) {
            throw new RuntimeException("Invalid PostgreSQL RLS role identifier: [{$role}].");
        }

        return $role;
    }
};
