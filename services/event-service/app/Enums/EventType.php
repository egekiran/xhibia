<?php

declare(strict_types=1);

namespace App\Enums;

enum EventType: string
{
    case Exhibition = 'exhibition';
    case Conference = 'conference';
    case Concert = 'concert';
    case Gallery = 'gallery';

    /**
     * @return array{
     *     has_exhibitors: bool,
     *     requires_badge_printing: bool,
     *     allow_walk_in_sales: bool,
     *     collect_company_info: bool,
     * }
     */
    public function defaultSettings(): array
    {
        return match ($this) {
            self::Exhibition, self::Conference => [
                'has_exhibitors' => true,
                'requires_badge_printing' => true,
                'allow_walk_in_sales' => true,
                'collect_company_info' => true,
            ],
            self::Concert => [
                'has_exhibitors' => false,
                'requires_badge_printing' => false,
                'allow_walk_in_sales' => false,
                'collect_company_info' => false,
            ],
            self::Gallery => [
                'has_exhibitors' => false,
                'requires_badge_printing' => false,
                'allow_walk_in_sales' => true,
                'collect_company_info' => false,
            ],
        };
    }

    /**
     * Merge optional partial capability overrides over this event type's preset defaults.
     *
     * @param  array<string, mixed>|null  $overrides
     * @return array{
     *     has_exhibitors: bool,
     *     requires_badge_printing: bool,
     *     allow_walk_in_sales: bool,
     *     collect_company_info: bool,
     * }
     */
    public function resolveSettings(?array $overrides = null): array
    {
        $resolved = $this->defaultSettings();

        if ($overrides === null) {
            return $resolved;
        }

        foreach ($resolved as $key => $defaultValue) {
            if (! array_key_exists($key, $overrides) || $overrides[$key] === null) {
                continue;
            }

            $value = $overrides[$key];
            $resolved[$key] = is_bool($value)
                ? $value
                : filter_var($value, FILTER_VALIDATE_BOOLEAN);
        }

        return $resolved;
    }
}
