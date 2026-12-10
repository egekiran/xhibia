<?php

declare(strict_types=1);

namespace App\Actions\Auth;

use App\DTOs\ProvisionedExhibitorData;
use App\Enums\UserRole;
use App\Models\User;
use Illuminate\Database\QueryException;
use Illuminate\Support\Facades\DB;

final class ProvisionExhibitorAction
{
    private const string UPPER = 'ABCDEFGHJKLMNPQRSTUVWXYZ';

    private const string LOWER = 'abcdefghijkmnopqrstuvwxyz';

    private const string DIGITS = '23456789';

    private const string SYMBOLS = '!@#$%&*?';

    public function execute(string $name, string $email): ProvisionedExhibitorData
    {
        $normalizedEmail = strtolower(trim($email));
        $normalizedName = trim($name);

        $existing = User::query()->where('email', $normalizedEmail)->first();
        if ($existing !== null) {
            return new ProvisionedExhibitorData(
                userId: $existing->id,
                email: $existing->email,
                created: false,
            );
        }

        $temporaryPassword = $this->generateTemporaryPassword();

        try {
            $createdUser = DB::transaction(static function () use (
                $normalizedName,
                $normalizedEmail,
                $temporaryPassword,
            ): User {
                return User::query()->create([
                    'name' => $normalizedName,
                    'email' => $normalizedEmail,
                    'password' => $temporaryPassword,
                    'role' => UserRole::Exhibitor,
                    'event_id' => null,
                    'is_active' => true,
                ]);
            });
        } catch (QueryException $e) {
            // Handle concurrent provisioning race gracefully without overwriting existing user.
            $raced = User::query()->where('email', $normalizedEmail)->first();
            if ($raced !== null) {
                return new ProvisionedExhibitorData(
                    userId: $raced->id,
                    email: $raced->email,
                    created: false,
                );
            }

            throw $e;
        }

        return new ProvisionedExhibitorData(
            userId: $createdUser->id,
            email: $createdUser->email,
            created: true,
            temporaryPassword: $temporaryPassword,
        );
    }

    private function generateTemporaryPassword(int $length = 12): string
    {
        $chars = [
            self::UPPER[random_int(0, strlen(self::UPPER) - 1)],
            self::LOWER[random_int(0, strlen(self::LOWER) - 1)],
            self::DIGITS[random_int(0, strlen(self::DIGITS) - 1)],
            self::SYMBOLS[random_int(0, strlen(self::SYMBOLS) - 1)],
        ];

        $alphabet = self::UPPER.self::LOWER.self::DIGITS.self::SYMBOLS;
        $maxIndex = strlen($alphabet) - 1;

        while (count($chars) < $length) {
            $chars[] = $alphabet[random_int(0, $maxIndex)];
        }

        // Fisher-Yates shuffle using CSPRNG random_int.
        for ($i = count($chars) - 1; $i > 0; $i--) {
            $j = random_int(0, $i);
            [$chars[$i], $chars[$j]] = [$chars[$j], $chars[$i]];
        }

        return implode('', $chars);
    }
}
