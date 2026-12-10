<?php

declare(strict_types=1);

namespace App\Actions\Exhibitors;

use App\Contracts\AuthServiceClient;
use App\Contracts\EventBusPublisher;
use App\DTOs\ExhibitorImportResult;
use App\Enums\ExhibitorStatus;
use App\Enums\UserRole;
use App\Models\Event;
use App\Models\Exhibitor;
use App\Services\EventAuthorizationService;
use Illuminate\Http\UploadedFile;
use Illuminate\Support\Facades\Log;
use Illuminate\Validation\ValidationException;
use Throwable;

final readonly class ImportExhibitorsCsvAction
{
    private const int MAX_ROWS = 500;

    public function __construct(
        private EventAuthorizationService $authorization,
        private AuthServiceClient $authClient,
        private EventBusPublisher $publisher,
    ) {}

    public function execute(
        Event $event,
        UploadedFile $file,
        string $actorUserId,
        UserRole $actorRole,
        ?string $jwtEventId,
        string $bearerToken,
    ): ExhibitorImportResult {
        $this->authorization->assertCanManageEvent($event, $actorUserId, $actorRole, $jwtEventId);

        $parsed = $this->parseCsv($file);
        $headerMap = $parsed['headers'];
        $rows = $parsed['rows'];

        $created = 0;
        $skipped = 0;
        $failed = 0;
        /** @var list<array{row: int, email: string, reason: string}> $errors */
        $errors = [];

        foreach ($rows as $entry) {
            $rowNumber = $entry['row'];
            $cells = $entry['cells'];

            $companyName = $this->cellValue($cells, $headerMap, 'company_name');
            $rawEmail = $this->cellValue($cells, $headerMap, 'email');
            $email = strtolower($rawEmail);
            $boothNumber = $this->cellValue($cells, $headerMap, 'booth_number');
            $rawStaffQuota = $this->cellValue($cells, $headerMap, 'staff_quota');
            $rawInviteeQuota = $this->cellValue($cells, $headerMap, 'invitee_quota');
            $description = $this->cellValue($cells, $headerMap, 'description');

            $validationError = $this->validateRow(
                $companyName,
                $email,
                $boothNumber,
                $rawStaffQuota,
                $rawInviteeQuota,
            );
            if ($validationError !== null) {
                $failed++;
                $errors[] = [
                    'row' => $rowNumber,
                    'email' => $rawEmail,
                    'reason' => $validationError,
                ];

                continue;
            }

            $staffQuota = $rawStaffQuota !== '' ? (int) $rawStaffQuota : Exhibitor::DEFAULT_STAFF_QUOTA;
            $inviteeQuota = $rawInviteeQuota !== '' ? (int) $rawInviteeQuota : Exhibitor::DEFAULT_INVITEE_QUOTA;

            // Fast duplicate check on (event_id, company_name) before hitting auth-service.
            $companyExists = Exhibitor::query()
                ->where('event_id', $event->id)
                ->whereRaw('LOWER(company_name) = ?', [strtolower($companyName)])
                ->exists();

            if ($companyExists) {
                $skipped++;

                continue;
            }

            try {
                $account = $this->authClient->provisionExhibitor(
                    name: $companyName,
                    email: $email,
                    bearerToken: $bearerToken,
                );
            } catch (Throwable $e) {
                $failed++;
                $errors[] = [
                    'row' => $rowNumber,
                    'email' => $email,
                    'reason' => $e->getMessage(),
                ];

                continue;
            }

            // Duplicate check on (event_id, owner_user_id).
            $ownerExists = Exhibitor::query()
                ->where('event_id', $event->id)
                ->where('owner_user_id', $account->userId)
                ->exists();

            if ($ownerExists) {
                $skipped++;

                continue;
            }

            $exhibitor = Exhibitor::query()->create([
                'event_id' => $event->id,
                'owner_user_id' => $account->userId,
                'company_name' => $companyName,
                'booth_number' => $boothNumber !== '' ? $boothNumber : null,
                'description' => $description !== '' ? $description : null,
                'status' => ExhibitorStatus::Approved,
                'staff_quota' => $staffQuota,
                'invitee_quota' => $inviteeQuota,
            ]);

            $payload = [
                'event_type' => 'exhibitor.account_provisioned',
                'event_id' => $event->id,
                'event_title' => $event->title,
                'company_name' => $exhibitor->company_name,
                'email' => $account->email,
                'booth_number' => $exhibitor->booth_number,
                'staff_quota' => $exhibitor->staff_quota,
                'invitee_quota' => $exhibitor->invitee_quota,
                'is_new_account' => $account->created,
            ];

            if ($account->created && $account->temporaryPassword !== null) {
                $payload['temporary_password'] = $account->temporaryPassword;
            }

            try {
                $this->publisher->publish('exhibitor.account_provisioned', $payload);
            } catch (Throwable $e) {
                Log::warning('Failed to publish exhibitor.account_provisioned event', [
                    'event_id' => $event->id,
                    'exhibitor_id' => $exhibitor->id,
                    'error' => $e->getMessage(),
                ]);
            }

            $created++;
        }

        return new ExhibitorImportResult(
            totalRows: count($rows),
            created: $created,
            skipped: $skipped,
            failed: $failed,
            errors: $errors,
        );
    }

    /**
     * @return array{headers: array<string, int>, rows: list<array{row: int, cells: list<string>}>}
     */
    private function parseCsv(UploadedFile $file): array
    {
        $realPath = $file->getRealPath();
        if ($realPath === false) {
            throw ValidationException::withMessages([
                'file' => ['Unable to read the uploaded CSV file.'],
            ]);
        }

        $handle = fopen($realPath, 'rb');
        if ($handle === false) {
            throw ValidationException::withMessages([
                'file' => ['Unable to open the uploaded CSV file.'],
            ]);
        }

        try {
            $headerRow = fgetcsv($handle, 0, ',', '"', '');
            if (! is_array($headerRow) || $headerRow === []) {
                throw ValidationException::withMessages([
                    'file' => ['CSV file is empty or missing a header row.'],
                ]);
            }

            $headerMap = [];
            foreach ($headerRow as $idx => $rawHeader) {
                $cleaned = strtolower(trim(preg_replace('/^\xEF\xBB\xBF/', '', (string) $rawHeader) ?? ''));
                if ($cleaned !== '' && ! array_key_exists($cleaned, $headerMap)) {
                    $headerMap[$cleaned] = $idx;
                }
            }

            if (! array_key_exists('company_name', $headerMap) || ! array_key_exists('email', $headerMap)) {
                throw ValidationException::withMessages([
                    'file' => ['CSV header must include both "company_name" and "email" columns.'],
                ]);
            }

            /** @var list<array{row: int, cells: list<string>}> $rows */
            $rows = [];
            $lineNumber = 1;

            while (($rawRow = fgetcsv($handle, 0, ',', '"', '')) !== false) {
                $lineNumber++;
                $cells = array_map(static fn (mixed $v): string => trim((string) $v), $rawRow);

                // Ignore completely blank trailing lines.
                if (implode('', $cells) === '') {
                    continue;
                }

                $rows[] = [
                    'row' => $lineNumber,
                    'cells' => $cells,
                ];

                if (count($rows) > self::MAX_ROWS) {
                    throw ValidationException::withMessages([
                        'file' => ['CSV exceeds the maximum limit of '.self::MAX_ROWS.' data rows.'],
                    ]);
                }
            }

            return [
                'headers' => $headerMap,
                'rows' => $rows,
            ];
        } finally {
            fclose($handle);
        }
    }

    /**
     * @param  list<string>  $cells
     * @param  array<string, int>  $headerMap
     */
    private function cellValue(array $cells, array $headerMap, string $column): string
    {
        if (! array_key_exists($column, $headerMap)) {
            return '';
        }

        return $cells[$headerMap[$column]] ?? '';
    }

    private function validateRow(
        string $companyName,
        string $email,
        string $boothNumber,
        string $rawStaffQuota,
        string $rawInviteeQuota,
    ): ?string {
        if ($companyName === '') {
            return 'company_name is required.';
        }

        if (mb_strlen($companyName) > 255) {
            return 'company_name must not exceed 255 characters.';
        }

        if ($email === '' || filter_var($email, FILTER_VALIDATE_EMAIL) === false) {
            return 'A valid email address is required.';
        }

        if (mb_strlen($email) > 255) {
            return 'email must not exceed 255 characters.';
        }

        if ($boothNumber !== '' && mb_strlen($boothNumber) > 50) {
            return 'booth_number must not exceed 50 characters.';
        }

        if ($rawStaffQuota !== '' && (! ctype_digit($rawStaffQuota) || (int) $rawStaffQuota > 10000)) {
            return 'staff_quota must be a non-negative integer (0-10000).';
        }

        if ($rawInviteeQuota !== '' && (! ctype_digit($rawInviteeQuota) || (int) $rawInviteeQuota > 10000)) {
            return 'invitee_quota must be a non-negative integer (0-10000).';
        }

        return null;
    }
}
