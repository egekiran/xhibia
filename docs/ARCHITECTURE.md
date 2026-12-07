# Xhibia — System Architecture

> Single source of truth for the Xhibia polyglot microservices monorepo. All services, infrastructure, and client applications must adhere to this specification and [`.antigravityrules`](../.antigravityrules).

---

## 1. High-Level Overview

Xhibia is a multi-tenant event, exhibition, ticketing, and check-in platform built as a polyglot microservices monorepo. Each service owns its own isolated datastore, communicates strictly over documented contracts, and runs in containers orchestrated via Docker Compose (development) and Kubernetes / Hetzner (production).

```mermaid
flowchart TB
    subgraph Clients
        Web["Web Portal\n(Vue 3 + TS)"]
        Kiosk["Kiosk App\n(Tauri + Vue 3)"]
        External["Headless / External Clients\n(X-Event-API-Key)"]
    end

    Gateway["API Gateway\n(Nginx :8080 -> :80)"]

    Web --> Gateway
    Kiosk --> Gateway
    External --> Gateway

    subgraph Services["Internal Services (xhibia_net)"]
        Auth["auth-service\nLaravel :8001"]
        Event["event-service\nLaravel :8002"]
        Ticketing["ticketing-service\nGo :8003"]
        Payment["payment-service\nFastAPI :8004 (REST)\n:50051 (gRPC)"]
        Notify["notification-worker\nStateless Consumer"]
    end

    Gateway -->|"/api/v1/auth/*"| Auth
    Gateway -->|"/api/v1/events/*\n/api/v1/exhibitors/*"| Event
    Gateway -->|"/api/v1/tickets/*\n/api/v1/checkin/*"| Ticketing
    Gateway -->|"/api/v1/payments/*"| Payment

    Ticketing <-->|"gRPC :50051"| Payment

    subgraph Data["Shared Infrastructure (Isolated Logical Stores)"]
        PG[("PostgreSQL 16\nxhibia_auth\nxhibia_event\nxhibia_ticketing\nxhibia_payment")]
        Mongo[("MongoDB 7\nxhibia_catalog")]
        Redis[("Redis 7\nCache / Locks / Queues")]
        RMQ[("RabbitMQ 3\nAsync Event Bus")]
    end

    Auth --> PG
    Event --> PG
    Event --> Mongo
    Ticketing --> PG
    Ticketing --> Redis
    Payment --> PG

    Ticketing -->|"publish (e.g. ticket.issued)"| RMQ
    Payment -->|"publish payment events"| RMQ
    RMQ -->|"consume"| Notify
```

---

## 2. Services, Ports & Data Ownership

Strict database-per-service isolation is mandatory: **no service may ever read from or write to another service's database.**

| Service | Stack | Exposure / Internal Port(s) | Datastore(s) | Responsibility |
| :--- | :--- | :--- | :--- | :--- |
| `api-gateway` | Nginx (`nginx:alpine`) | Host `:8080` -> Container `:80` | None | Single HTTP ingress, routing, security headers, health probe |
| `auth-service` | Laravel (PHP) | Internal `:8001` (REST) | PostgreSQL (`xhibia_auth`) | User identity, RBAC, RS256 JWT issuance, Event API Key management |
| `event-service` | Laravel (PHP) | Internal `:8002` (REST) | PostgreSQL (`xhibia_event`) + MongoDB (`xhibia_catalog`) | Event lifecycle, tenant metadata, exhibitor profiles & flexible catalog schemas |
| `ticketing-service` | Go | Internal `:8003` (REST) | PostgreSQL (`xhibia_ticketing`) + Redis | High-concurrency ticket inventory, reservations, issuance, QR check-in |
| `payment-service` | Python / FastAPI | Internal `:8004` (REST), `:50051` (gRPC) | PostgreSQL (`xhibia_payment`) | Payment intents, provider webhooks, refunds, ledger records |
| `notification-worker` | Stateless Worker | None (Consumer only) | None (consumes RabbitMQ) | Transactional emails, ticket delivery, alerts driven by async events |

### Client Applications (`apps/`)

| Application | Stack | Purpose |
| :--- | :--- | :--- |
| `apps/web-portal` | Vue 3 (`<script setup lang="ts">`), Pinia, Tailwind CSS | Organizer, exhibitor, and visitor web portal |
| `apps/kiosk-app` | Tauri + Vue 3 (TypeScript) | On-site badge printing and QR check-in kiosk |

---

## 3. Infrastructure Components

All containers share a dedicated Docker bridge network named **`xhibia_net`**. Service-to-service hostnames resolve by container service name (e.g., `postgres`, `mongodb`, `redis`, `rabbitmq`, `payment-service`). Hardcoded `localhost` references are prohibited.

| Component | Image | Internal Port(s) | Default Host Port | Persistence Volume | Notes |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `postgres` | `postgres:16-alpine` | `5432` | `5432` | `postgres_data` | Initializes 4 isolated databases via `infra/postgres/init-databases.sql` |
| `mongodb` | `mongo:7` | `27017` | `27017` | `mongo_data` | Stores `xhibia_catalog` for flexible exhibitor/product documents |
| `redis` | `redis:7-alpine` | `6379` | `6379` | `redis_data` | Append-only persistence (`--appendonly yes`); locks, rate limits, inventory counters |
| `rabbitmq` | `rabbitmq:3-management-alpine` | `5672` (AMQP), `15672` (UI) | `5672`, `15672` | `rabbitmq_data` | Topic-based event broker for asynchronous domain events |
| `api-gateway` | `nginx:alpine` | `80` | `8080` | Config mount (read-only) | Configured via `infra/gateway/nginx.conf` |

---

## 4. API Gateway Routing Rules

All external HTTP traffic enters through `api-gateway` (host port `8080`, container port `80`).

| Path Prefix | Target Upstream | Protocol | Description |
| :--- | :--- | :--- | :--- |
| `GET /health` | Gateway (local) | HTTP | Returns `200 OK` with `{"status":"ok","service":"api-gateway"}` |
| `/api/v1/auth/*` | `http://auth-service:8001` | HTTP/1.1 | Authentication, token refresh, JWKS/public key, RBAC, API keys |
| `/api/v1/events/*` | `http://event-service:8002` | HTTP/1.1 | Event CRUD, schedules, tenant settings |
| `/api/v1/exhibitors/*` | `http://event-service:8002` | HTTP/1.1 | Exhibitor profiles, booths, MongoDB catalog entries |
| `/api/v1/tickets/*` | `http://ticketing-service:8003` | HTTP/1.1 | Ticket tiers, reservations, issuance, validation |
| `/api/v1/checkin/*` | `http://ticketing-service:8003` | HTTP/1.1 | QR scanning, gate check-in, attendance logs |
| `/api/v1/payments/*` | `http://payment-service:8004` | HTTP/1.1 | Checkout sessions, payment status, provider webhooks |

Every downstream service must also expose `GET /health` internally for container healthchecks and orchestration probes.

---

## 5. Inter-Service Communication Patterns

1. **External Synchronous (REST via API Gateway):**
   - All client traffic uses versioned REST endpoints under `/api/v1/...` routed through Nginx.
   - Standard proxy headers (`Host`, `X-Real-IP`, `X-Forwarded-For`, `X-Forwarded-Proto`) as well as `Authorization` and `X-Event-API-Key` are forwarded to upstream services.

2. **Internal Synchronous (gRPC):**
   - Used for low-latency, strongly typed internal RPCs where an immediate response is required.
   - Primary path: **`ticketing-service` <-> `payment-service`** on port `50051` (e.g., creating/verifying payment authorization before confirming ticket allocation).
   - Shared Protocol Buffer contracts live in `/proto`.

3. **Internal Asynchronous (RabbitMQ):**
   - Used for decoupled, event-driven side effects and eventual consistency across bounded contexts.
   - Domain events follow `<domain>.<action>` naming conventions (e.g., `ticket.issued`, `payment.succeeded`, `payment.failed`, `checkin.recorded`).
   - **`notification-worker`** subscribes to relevant queues to dispatch emails/notifications without blocking synchronous request paths.
   - Producers and consumers must enforce idempotency and use explicit acknowledgements with dead-letter queues for failed deliveries.

---

## 6. Security & Multi-Tenancy Model

### 6.1 Stateless Authentication (RS256 JWT)
- `auth-service` holds the RSA **Private Key** and issues short-lived access tokens signed with **RS256**.
- Downstream services (`event-service`, `ticketing-service`, `payment-service`) hold only the RSA **Public Key** (injected via environment/secrets) and verify JWT signatures locally without making synchronous calls to `auth-service`.
- Token claims include `sub` (user ID), `role`, and scoped `event_id` (where applicable).

### 6.2 Role-Based Access Control (RBAC)
Every protected endpoint enforces strict role authorization for the five canonical platform roles:
- `super_admin` — Platform-wide administration across all events.
- `organizer` — Full management of assigned event(s), exhibitors, ticketing, and reporting.
- `exhibitor` — Management of own exhibitor profile, booth catalog, and lead capture within an event.
- `visitor` — Registration, ticket purchase/viewing, and personal event schedule.
- `kiosk` — Restricted machine role for gate check-in and on-site badge scanning.

### 6.3 Multi-Tenant Event Isolation (Application + PostgreSQL RLS)
- Every event-scoped table includes a non-null `event_id` column.
- Isolation is enforced at **two layers** (defense in depth):
  1. **Application Layer:** Middleware extracts and validates `event_id` from the verified JWT or API key context and scopes all queries explicitly.
  2. **Database Layer (PostgreSQL RLS):** Row-Level Security policies are enabled on event-scoped tables using a per-transaction session setting (e.g., `SET LOCAL app.current_event_id = '<uuid>';`), guaranteeing that queries cannot leak rows across events even if an application filter is omitted.

### 6.4 External Headless Access (`X-Event-API-Key`)
- External websites, partner integrations, and headless storefronts authenticate scoped public/server-to-server requests using the `X-Event-API-Key` HTTP header.
- API keys are bound to a specific `event_id` and permission scope, hashed at rest, and validated before setting the tenant context for downstream queries.

---

## 7. Repository Structure

```text
xhibia/
├── .antigravityrules              # Engineering, security & stack standards
├── .env.example                   # Environment template (copied to local .env)
├── docker-compose.yml             # Local infrastructure & gateway stack
├── docs/
│   └── ARCHITECTURE.md            # System architecture (this document)
├── infra/
│   ├── gateway/
│   │   └── nginx.conf             # API Gateway Nginx configuration
│   ├── postgres/
│   │   └── init-databases.sql     # Automated creation of the 4 isolated DBs
│   └── k8s/                       # Kubernetes manifests (future deployment)
├── proto/                         # Shared gRPC .proto definitions
├── services/
│   ├── auth-service/              # Laravel (:8001)
│   ├── event-service/             # Laravel (:8002)
│   ├── ticketing-service/         # Go (:8003)
│   ├── payment-service/           # Python / FastAPI (:8004, gRPC :50051)
│   └── notification-worker/       # Stateless RabbitMQ consumer
└── apps/
    ├── web-portal/                # Vue 3 + TypeScript
    └── kiosk-app/                 # Tauri + Vue 3
```
