from __future__ import annotations

import asyncio
import time
from dataclasses import dataclass
from uuid import UUID

import httpx
import jwt
from fastapi import Depends, HTTPException, Request, status
from fastapi.security import HTTPAuthorizationCredentials, HTTPBearer

from app.core.config import Settings, get_settings
from app.core.exceptions import InvalidTokenError

ALLOWED_ROLES: frozenset[str] = frozenset(
    {"super_admin", "organizer", "exhibitor", "visitor", "kiosk"}
)

bearer_scheme = HTTPBearer(auto_error=False)


@dataclass(frozen=True, slots=True)
class AuthContext:
    user_id: UUID
    email: str
    role: str
    event_id: UUID | None


class JwtVerifier:
    """Stateless RS256 JWT verifier backed by auth-service's cached RSA public key."""

    ALGORITHM = "RS256"

    def __init__(self, settings: Settings) -> None:
        self._settings = settings
        self._cached_pem: str | None = None
        self._cache_expires_at: float = 0.0
        self._lock = asyncio.Lock()

    async def verify(self, token: str) -> AuthContext:
        if not token or not token.strip():
            raise InvalidTokenError("Access token is empty.")

        public_key_pem = await self._resolve_public_key_pem()

        try:
            payload = jwt.decode(
                token,
                public_key_pem,
                algorithms=[self.ALGORITHM],
                issuer=self._settings.jwt_issuer,
                options={"require": ["sub", "email", "role", "iss", "iat", "exp"]},
            )
        except jwt.PyJWTError as exc:
            raise InvalidTokenError("Invalid or expired access token.") from exc

        role = payload.get("role")
        if not isinstance(role, str) or role not in ALLOWED_ROLES:
            raise InvalidTokenError("Access token contains an invalid role claim.")

        email = payload.get("email")
        if not isinstance(email, str) or not email:
            raise InvalidTokenError("Access token contains an invalid email claim.")

        try:
            user_id = UUID(str(payload["sub"]))
        except ValueError as exc:
            raise InvalidTokenError("Access token sub claim is not a valid UUID.") from exc

        raw_event_id = payload.get("event_id")
        event_id: UUID | None = None
        if raw_event_id is not None:
            try:
                event_id = UUID(str(raw_event_id))
            except ValueError as exc:
                raise InvalidTokenError(
                    "Access token event_id claim is not a valid UUID."
                ) from exc

        return AuthContext(
            user_id=user_id,
            email=email,
            role=role,
            event_id=event_id,
        )

    async def _resolve_public_key_pem(self) -> str:
        inline = self._settings.jwt_public_key
        if inline and inline.strip():
            return inline.strip().replace("\\n", "\n")

        now = time.monotonic()
        if self._cached_pem is not None and now < self._cache_expires_at:
            return self._cached_pem

        async with self._lock:
            now = time.monotonic()
            if self._cached_pem is not None and now < self._cache_expires_at:
                return self._cached_pem

            pem = await self._fetch_public_key()
            self._cached_pem = pem
            self._cache_expires_at = time.monotonic() + max(
                60, self._settings.jwt_public_key_cache_ttl
            )
            return pem

    async def _fetch_public_key(self) -> str:
        url = self._settings.auth_service_public_key_url
        if not url:
            raise RuntimeError("AUTH_SERVICE_PUBLIC_KEY_URL is not configured.")

        async with httpx.AsyncClient(timeout=self._settings.jwt_public_key_http_timeout) as client:
            response = await client.get(url, headers={"Accept": "application/json"})

        if response.status_code != 200:
            raise RuntimeError(
                f"Failed to fetch RSA public key from auth-service (HTTP {response.status_code})."
            )

        data = response.json()
        public_key = data.get("public_key")
        if not isinstance(public_key, str) or not public_key.strip():
            raise RuntimeError("Auth service response did not include a valid public_key PEM.")

        return public_key.strip()

    def clear_cache(self) -> None:
        self._cached_pem = None
        self._cache_expires_at = 0.0


def create_jwt_verifier(settings: Settings | None = None) -> JwtVerifier:
    return JwtVerifier(settings or get_settings())


async def get_current_auth(
    request: Request,
    credentials: HTTPAuthorizationCredentials | None = Depends(bearer_scheme),
) -> AuthContext:
    if credentials is None or credentials.scheme.lower() != "bearer":
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Unauthenticated.",
        )

    verifier: JwtVerifier = request.app.state.jwt_verifier
    try:
        return await verifier.verify(credentials.credentials)
    except InvalidTokenError as exc:
        raise HTTPException(
            status_code=status.HTTP_401_UNAUTHORIZED,
            detail="Unauthenticated.",
        ) from exc
