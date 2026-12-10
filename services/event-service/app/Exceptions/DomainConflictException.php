<?php

declare(strict_types=1);

namespace App\Exceptions;

use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\HttpKernel\Exception\HttpException;

final class DomainConflictException extends HttpException
{
    public function __construct(
        private readonly string $errorCode,
        string $message,
    ) {
        parent::__construct(Response::HTTP_CONFLICT, $message);
    }

    public function errorCode(): string
    {
        return $this->errorCode;
    }
}
