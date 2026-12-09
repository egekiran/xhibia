<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Exceptions\InvalidTokenException;
use App\Services\JwtVerifierService;
use Closure;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final readonly class JwtAuthenticate
{
    public function __construct(
        private JwtVerifierService $jwtVerifier,
    ) {}

    /**
     * @param  Closure(Request): Response  $next
     *
     * @throws AuthenticationException
     */
    public function handle(Request $request, Closure $next): Response
    {
        $token = $request->bearerToken();
        if ($token === null || trim($token) === '') {
            throw new AuthenticationException('Unauthenticated.');
        }

        try {
            $payload = $this->jwtVerifier->verify($token);
        } catch (InvalidTokenException) {
            throw new AuthenticationException('Unauthenticated.');
        }

        $request->attributes->set('auth_user_id', $payload->sub);
        $request->attributes->set('auth_role', $payload->role->value);
        $request->attributes->set('auth_event_id', $payload->eventId);
        $request->attributes->set('jwt_payload', $payload);

        return $next($request);
    }
}
