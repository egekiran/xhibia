<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Exceptions\InvalidTokenException;
use App\Models\User;
use App\Services\JwtService;
use Closure;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Http\Request;
use Illuminate\Support\Facades\Auth;
use Symfony\Component\HttpFoundation\Response;

final readonly class JwtAuthenticate
{
    public function __construct(
        private JwtService $jwtService,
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
            $payload = $this->jwtService->verifyAccessToken($token);
        } catch (InvalidTokenException) {
            throw new AuthenticationException('Unauthenticated.');
        }

        $user = User::query()->find($payload->sub);
        if ($user === null || ! $user->is_active) {
            throw new AuthenticationException('Unauthenticated.');
        }

        Auth::setUser($user);
        $request->setUserResolver(static fn (): User => $user);
        $request->attributes->set('jwt_payload', $payload);

        return $next($request);
    }
}
