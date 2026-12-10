<?php

declare(strict_types=1);

namespace App\Http\Controllers\Api\V1;

use App\Actions\Auth\LoginUserAction;
use App\Actions\Auth\LogoutUserAction;
use App\Actions\Auth\ProvisionExhibitorAction;
use App\Actions\Auth\RefreshTokensAction;
use App\Actions\Auth\RegisterUserAction;
use App\Http\Controllers\Controller;
use App\Http\Requests\Auth\LoginRequest;
use App\Http\Requests\Auth\LogoutRequest;
use App\Http\Requests\Auth\ProvisionExhibitorRequest;
use App\Http\Requests\Auth\RefreshTokenRequest;
use App\Http\Requests\Auth\RegisterRequest;
use App\Http\Resources\AuthTokenResource;
use App\Http\Resources\ProvisionedExhibitorResource;
use App\Http\Resources\UserResource;
use App\Services\JwtService;
use Illuminate\Http\JsonResponse;
use Illuminate\Http\Request;
use Symfony\Component\HttpFoundation\Response;

class AuthController extends Controller
{
    public function register(RegisterRequest $request, RegisterUserAction $action): JsonResponse
    {
        $tokens = $action->execute(
            name: $request->string('name')->toString(),
            email: $request->string('email')->toString(),
            password: $request->string('password')->toString(),
        );

        return (new AuthTokenResource($tokens))
            ->response()
            ->setStatusCode(Response::HTTP_CREATED);
    }

    public function login(LoginRequest $request, LoginUserAction $action): JsonResponse
    {
        $tokens = $action->execute(
            email: $request->string('email')->toString(),
            password: $request->string('password')->toString(),
        );

        return (new AuthTokenResource($tokens))
            ->response()
            ->setStatusCode(Response::HTTP_OK);
    }

    public function refresh(RefreshTokenRequest $request, RefreshTokensAction $action): JsonResponse
    {
        $tokens = $action->execute(
            rawRefreshToken: $request->string('refresh_token')->toString(),
        );

        return (new AuthTokenResource($tokens))
            ->response()
            ->setStatusCode(Response::HTTP_OK);
    }

    public function logout(LogoutRequest $request, LogoutUserAction $action): JsonResponse
    {
        $action->execute(
            rawRefreshToken: $request->string('refresh_token')->toString(),
        );

        return response()->json([
            'message' => 'Logged out successfully.',
        ], Response::HTTP_OK);
    }

    public function me(Request $request): UserResource
    {
        return new UserResource($request->user());
    }

    public function provisionExhibitor(
        ProvisionExhibitorRequest $request,
        ProvisionExhibitorAction $action,
    ): JsonResponse {
        $result = $action->execute(
            name: $request->string('name')->toString(),
            email: $request->string('email')->toString(),
        );

        return (new ProvisionedExhibitorResource($result))
            ->response()
            ->setStatusCode($result->created ? Response::HTTP_CREATED : Response::HTTP_OK);
    }

    public function publicKey(JwtService $jwtService): JsonResponse
    {
        return response()->json([
            'algorithm' => $jwtService->algorithm(),
            'issuer' => $jwtService->issuer(),
            'public_key' => $jwtService->getPublicKeyPem(),
        ], Response::HTTP_OK);
    }
}
