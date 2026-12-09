<?php

declare(strict_types=1);

namespace Tests\Feature\Rls;

use App\Models\Event;
use App\Models\Exhibitor;
use App\Models\ExhibitorInvitee;
use App\Models\ExhibitorStaff;
use App\Services\EventContextService;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;
use Illuminate\Support\Str;
use Tests\Feature\EventTestCase;

class RowLevelSecurityIsolationTest extends EventTestCase
{
    public function test_postgres_rls_isolates_exhibitors_without_where_clause(): void
    {
        $this->assertSame('pgsql', DB::getDriverName(), 'RLS proof must execute against PostgreSQL.');

        $eventA = Event::factory()->published()->create(['title' => 'Event A']);
        $eventB = Event::factory()->published()->create(['title' => 'Event B']);

        $exhibitorsA = Exhibitor::factory()->count(2)->approved()->create(['event_id' => $eventA->id]);
        $exhibitorsB = Exhibitor::factory()->count(2)->approved()->create(['event_id' => $eventB->id]);

        ExhibitorStaff::query()->create([
            'event_id' => $eventA->id,
            'exhibitor_id' => $exhibitorsA[0]->id,
            'full_name' => 'Staff A',
            'email' => 'staff-a@example.com',
            'title' => 'Manager',
        ]);
        ExhibitorStaff::query()->create([
            'event_id' => $eventB->id,
            'exhibitor_id' => $exhibitorsB[0]->id,
            'full_name' => 'Staff B',
            'email' => 'staff-b@example.com',
            'title' => 'Manager',
        ]);

        ExhibitorInvitee::query()->create([
            'event_id' => $eventA->id,
            'exhibitor_id' => $exhibitorsA[0]->id,
            'full_name' => 'Invitee A',
            'email' => 'invitee-a@example.com',
            'company_name' => 'Org A',
        ]);
        ExhibitorInvitee::query()->create([
            'event_id' => $eventB->id,
            'exhibitor_id' => $exhibitorsB[0]->id,
            'full_name' => 'Invitee B',
            'email' => 'invitee-b@example.com',
            'company_name' => 'Org B',
        ]);

        $eventContext = app(EventContextService::class);

        // 1. Set app.current_event_id to Event A and run raw SELECT * WITHOUT a WHERE clause.
        $rowsForA = $eventContext->runInScope($eventA->id, static fn (): array => [
            'exhibitors' => DB::select('SELECT * FROM exhibitors'),
            'staff' => DB::select('SELECT * FROM exhibitor_staff'),
            'invitees' => DB::select('SELECT * FROM exhibitor_invitees'),
        ]);

        $returnedIdsA = collect($rowsForA['exhibitors'])->pluck('id')->sort()->values()->all();
        $expectedIdsA = $exhibitorsA->pluck('id')->sort()->values()->all();

        $this->assertCount(2, $rowsForA['exhibitors']);
        $this->assertSame($expectedIdsA, $returnedIdsA);
        $this->assertCount(1, $rowsForA['staff']);
        $this->assertSame($eventA->id, $rowsForA['staff'][0]->event_id);
        $this->assertCount(1, $rowsForA['invitees']);
        $this->assertSame($eventA->id, $rowsForA['invitees'][0]->event_id);

        // 2. Switch app.current_event_id to Event B and assert ONLY Event B rows are returned.
        $rowsForB = $eventContext->runInScope($eventB->id, static fn (): array => DB::select('SELECT * FROM exhibitors'));

        $returnedIdsB = collect($rowsForB)->pluck('id')->sort()->values()->all();
        $expectedIdsB = $exhibitorsB->pluck('id')->sort()->values()->all();

        $this->assertCount(2, $rowsForB);
        $this->assertSame($expectedIdsB, $returnedIdsB);

        // 3. When app.current_event_id is unset under the non-superuser RLS role, fail closed (0 rows).
        $rlsRole = $eventContext->rlsRoleName();
        $rowsWhenUnset = [];

        try {
            DB::transaction(function () use ($rlsRole, &$rowsWhenUnset): void {
                DB::statement("SET LOCAL ROLE \"{$rlsRole}\"");
                DB::selectOne("SELECT set_config('app.current_event_id', '', true)");
                $rowsWhenUnset = DB::select('SELECT * FROM exhibitors');
            });
        } finally {
            DB::statement('RESET ROLE');
        }

        $this->assertSame([], $rowsWhenUnset);
    }

    public function test_postgres_rls_blocks_cross_event_insert_via_with_check_policy(): void
    {
        $eventA = Event::factory()->create();
        $eventB = Event::factory()->create();
        $eventContext = app(EventContextService::class);

        $this->expectException(QueryException::class);

        $eventContext->runInScope($eventA->id, static function () use ($eventB): void {
            DB::table('exhibitors')->insert([
                'id' => Str::uuid()->toString(),
                'event_id' => $eventB->id,
                'company_name' => 'Cross-Tenant Violation Co',
                'status' => 'pending',
                'created_at' => now(),
                'updated_at' => now(),
            ]);
        });
    }
}
