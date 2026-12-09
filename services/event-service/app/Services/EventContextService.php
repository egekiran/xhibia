<?php

declare(strict_types=1);

namespace App\Services;

use Closure;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use InvalidArgumentException;
use RuntimeException;

class EventContextService
{
    /**
     * Execute a callback inside a PostgreSQL transaction scoped to a single event_id
     * using the non-superuser NOBYPASSRLS role so Row-Level Security is strictly enforced.
     *
     * @template T
     *
     * @param  Closure(): T  $callback
     * @return T
     */
    public function runInScope(string $eventId, Closure $callback): mixed
    {
        if (! Str::isUuid($eventId)) {
            throw new InvalidArgumentException("Invalid event UUID for RLS context: [{$eventId}].");
        }

        $isPgsql = DB::getDriverName() === 'pgsql';
        $wasInTransaction = DB::transactionLevel() > 0;
        $previousEventId = ($wasInTransaction && $isPgsql)
            ? (string) (DB::selectOne("SELECT current_setting('app.current_event_id', true) AS val")->val ?? '')
            : '';

        try {
            return DB::transaction(function () use ($eventId, $callback, $isPgsql): mixed {
                if ($isPgsql) {
                    $rlsRole = $this->rlsRoleName();
                    DB::statement("SET LOCAL ROLE \"{$rlsRole}\"");
                    DB::selectOne("SELECT set_config('app.current_event_id', ?, true)", [$eventId]);
                }

                return $callback();
            });
        } finally {
            if ($wasInTransaction && $isPgsql) {
                DB::statement('RESET ROLE');
                DB::selectOne("SELECT set_config('app.current_event_id', ?, true)", [$previousEventId]);
            }
        }
    }

    public function rlsRoleName(): string
    {
        $role = (string) config('database.connections.pgsql.rls_role', 'xhibia_event_app');

        if (! preg_match('/^[a-z_][a-z0-9_]*$/', $role)) {
            throw new RuntimeException("Invalid PostgreSQL RLS role identifier: [{$role}].");
        }

        return $role;
    }
}
