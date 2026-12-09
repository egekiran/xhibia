<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use Closure;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;
use Symfony\Component\HttpKernel\Exception\AccessDeniedHttpException;

final class RequireRole
{
    /**
     * @param  Closure(Request): Response  $next
     *
     * @throws AuthenticationException
     */
    public function handle(Request $request, Closure $next, string ...$roles): Response
    {
        $role = $request->attributes->get('auth_role');
        if (! is_string($role) || $role === '') {
            throw new AuthenticationException('Unauthenticated.');
        }

        if (! in_array($role, $roles, true)) {
            throw new AccessDeniedHttpException('Forbidden: insufficient role permissions.');
        }

        return $next($request);
    }
}
