<?php

declare(strict_types=1);

namespace App\Http\Middleware;

use App\Models\EventApiKey;
use Carbon\CarbonImmutable;
use Closure;
use Illuminate\Auth\AuthenticationException;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

final class AuthenticateEventApiKey
{
    /**
     * @param  Closure(Request): Response  $next
     *
     * @throws AuthenticationException
     */
    public function handle(Request $request, Closure $next): Response
    {
        $rawKey = $request->header('X-Event-API-Key');
        if (! is_string($rawKey) || trim($rawKey) === '') {
            throw new AuthenticationException('Missing or invalid X-Event-API-Key header.');
        }

        $apiKey = EventApiKey::query()
            ->with('event')
            ->where('key_hash', hash('sha256', trim($rawKey)))
            ->where('is_active', true)
            ->first();

        if ($apiKey === null) {
            throw new AuthenticationException('Missing or invalid X-Event-API-Key header.');
        }

        $apiKey->forceFill([
            'last_used_at' => CarbonImmutable::now(),
        ])->save();

        $request->attributes->set('current_event_id', $apiKey->event_id);
        $request->attributes->set('current_event', $apiKey->event);
        $request->attributes->set('event_api_key_id', $apiKey->id);

        return $next($request);
    }
}
