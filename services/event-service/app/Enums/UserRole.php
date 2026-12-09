<?php

declare(strict_types=1);

namespace App\Enums;

enum UserRole: string
{
    case SuperAdmin = 'super_admin';
    case Organizer = 'organizer';
    case Exhibitor = 'exhibitor';
    case Visitor = 'visitor';
    case Kiosk = 'kiosk';
}
