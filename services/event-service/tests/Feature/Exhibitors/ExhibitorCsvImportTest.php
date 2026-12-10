<?php

declare(strict_types=1);

namespace Tests\Feature\Exhibitors;

use App\Contracts\AuthServiceClient;
use App\Contracts\EventBusPublisher;
use App\DTOs\ProvisionedExhibitorAccount;
use App\Enums\UserRole;
use App\Models\Event;
use App\Models\Exhibitor;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Str;
use Tests\Feature\EventTestCase;

class ExhibitorCsvImportTest extends EventTestCase
{
    public function test_organizer_can_bulk_import_exhibitors_with_partial_errors_duplicate_skipping_and_event_dispatch(): void
    {
        $organizerId = Str::uuid()->toString();
        $event = Event::factory()->published()->create([
            'organizer_id' => $organizerId,
            'title' => 'Istanbul Tech Expo 2027',
        ]);

        // Pre-existing exhibitor to verify duplicate skipping by company_name.
        Exhibitor::factory()->approved()->create([
            'event_id' => $event->id,
            'company_name' => 'Existing Co',
        ]);

        $existingUserId = Str::uuid()->toString();
        $newUserId = Str::uuid()->toString();

        $fakeAuthClient = new class($newUserId, $existingUserId) implements AuthServiceClient
        {
            /** @var list<array{name: string, email: string}> */
            public array $calls = [];

            public function __construct(
                private readonly string $newUserId,
                private readonly string $existingUserId,
            ) {}

            public function provisionExhibitor(
                string $name,
                string $email,
                string $bearerToken,
            ): ProvisionedExhibitorAccount {
                $this->calls[] = ['name' => $name, 'email' => $email];

                if ($email === 'returning@oldpartner.io') {
                    return new ProvisionedExhibitorAccount(
                        userId: $this->existingUserId,
                        email: $email,
                        created: false,
                        temporaryPassword: null,
                    );
                }

                return new ProvisionedExhibitorAccount(
                    userId: $this->newUserId,
                    email: $email,
                    created: true,
                    temporaryPassword: 'TempPass99!a',
                );
            }
        };

        $fakePublisher = new class implements EventBusPublisher
        {
            /** @var list<array{routing_key: string, payload: array<string, mixed>}> */
            public array $messages = [];

            public function publish(string $routingKey, array $payload): void
            {
                $this->messages[] = [
                    'routing_key' => $routingKey,
                    'payload' => $payload,
                ];
            }
        };

        $this->app->instance(AuthServiceClient::class, $fakeAuthClient);
        $this->app->instance(EventBusPublisher::class, $fakePublisher);

        $csvContent = implode("\n", [
            'Company_Name, Email ,Booth_Number,Staff_Quota,Invitee_Quota,Description',
            'Quantum Sensors,booth@quantum.io,A10,8,20,Industrial IoT sensors',
            'Returning Partner,returning@oldpartner.io,B04,,,Existing account exhibitor',
            'Existing Co,dup@existing.io,C01,5,10,Should be skipped',
            'Broken Exhibitor,not-an-email,D02,4,8,Invalid email row',
            'Negative Quota Corp,neg@corp.io,D03,-2,5,Invalid quota row',
        ]);

        $file = UploadedFile::fake()->createWithContent('exhibitors.csv', $csvContent);

        $response = $this->withToken($this->issueJwt(UserRole::Organizer, $organizerId, $event->id))
            ->post("/api/v1/events/{$event->id}/exhibitors/import", [
                'file' => $file,
            ], ['Accept' => 'application/json']);

        $response
            ->assertOk()
            ->assertJsonPath('data.total_rows', 5)
            ->assertJsonPath('data.created', 2)
            ->assertJsonPath('data.skipped', 1)
            ->assertJsonPath('data.failed', 2)
            ->assertJsonCount(2, 'data.errors')
            ->assertJsonPath('data.errors.0.row', 5)
            ->assertJsonPath('data.errors.0.email', 'not-an-email')
            ->assertJsonPath('data.errors.1.row', 6)
            ->assertJsonPath('data.errors.1.email', 'neg@corp.io');

        // Verify persisted quotas (custom & defaults).
        $quantum = Exhibitor::query()->where('company_name', 'Quantum Sensors')->first();
        $this->assertNotNull($quantum);
        $this->assertSame(8, $quantum->staff_quota);
        $this->assertSame(20, $quantum->invitee_quota);
        $this->assertSame('A10', $quantum->booth_number);

        $returning = Exhibitor::query()->where('company_name', 'Returning Partner')->first();
        $this->assertNotNull($returning);
        $this->assertSame(5, $returning->staff_quota);
        $this->assertSame(10, $returning->invitee_quota);

        // Verify RabbitMQ events: new account includes temporary_password; existing account omits it.
        $this->assertCount(2, $fakePublisher->messages);

        $firstMsg = $fakePublisher->messages[0];
        $this->assertSame('exhibitor.account_provisioned', $firstMsg['routing_key']);
        $this->assertSame('Istanbul Tech Expo 2027', $firstMsg['payload']['event_title']);
        $this->assertTrue($firstMsg['payload']['is_new_account']);
        $this->assertSame('TempPass99!a', $firstMsg['payload']['temporary_password']);
        $this->assertSame(8, $firstMsg['payload']['staff_quota']);
        $this->assertSame(20, $firstMsg['payload']['invitee_quota']);

        $secondMsg = $fakePublisher->messages[1];
        $this->assertSame('exhibitor.account_provisioned', $secondMsg['routing_key']);
        $this->assertFalse($secondMsg['payload']['is_new_account']);
        $this->assertArrayNotHasKey('temporary_password', $secondMsg['payload']);
    }

    public function test_exhibitor_and_unrelated_organizer_cannot_import_csv(): void
    {
        $organizerId = Str::uuid()->toString();
        $event = Event::factory()->published()->create(['organizer_id' => $organizerId]);
        $file = UploadedFile::fake()->createWithContent('exhibitors.csv', "company_name,email\nTest,test@example.com");

        $this->withToken($this->issueJwt(UserRole::Exhibitor, Str::uuid()->toString(), $event->id))
            ->post("/api/v1/events/{$event->id}/exhibitors/import", ['file' => $file], ['Accept' => 'application/json'])
            ->assertForbidden();

        $this->withToken($this->issueJwt(UserRole::Organizer, Str::uuid()->toString()))
            ->post("/api/v1/events/{$event->id}/exhibitors/import", ['file' => $file], ['Accept' => 'application/json'])
            ->assertForbidden();
    }
}
