# Xhibia

Xhibia is a multi-tenant exhibition, event management, ticketing, and on-site check-in platform built as a polyglot microservices monorepo. Each service owns its own isolated datastore, communicates strictly over REST, gRPC, or RabbitMQ, and runs locally via Docker Compose or in production on Kubernetes (MicroK8s / k3s / Hetzner) with Horizontal Pod Autoscaling.

---

## Architecture

```mermaid
flowchart TB
    subgraph Clients
        Web["Web Portal\nVue 3 + TS + Pinia"]
        Kiosk["Kiosk App\nTauri v2 (Rust) + Vue 3"]
        External["External / Headless Clients\nX-Event-API-Key"]
    end

    Gateway["API Gateway\nNginx (:8080 -> :80)"]

    Web --> Gateway
    Kiosk --> Gateway
    External --> Gateway

    subgraph Services["Internal Services (xhibia_net)"]
        Auth["auth-service\nLaravel 13 + FrankenPHP (:8001)"]
        Event["event-service\nLaravel 13 + FrankenPHP (:8002)"]
        Ticketing["ticketing-service\nGo 1.24 (:8003 + /metrics)"]
        Payment["payment-service\nPython / FastAPI (:8004, gRPC :50051)"]
        Notify["notification-worker\nPython Stateless Consumer (:8005)"]
    end

    Gateway -->|"/api/v1/auth/*"| Auth
    Gateway -->|"/api/v1/events/*\n/api/v1/exhibitors/*"| Event
    Gateway -->|"/api/v1/tickets/*\n/api/v1/checkin/*"| Ticketing
    Gateway -->|"/api/v1/payments/*"| Payment
    Gateway -->|"/"| Web

    Ticketing <-->|"gRPC :50051\nproto/payment.proto"| Payment

    subgraph Data["Isolated Logical Datastores & Broker"]
        PG[("PostgreSQL 16\nxhibia_auth | xhibia_event (RLS)\nxhibia_ticketing | xhibia_payment")]
        Mongo[("MongoDB 7\nxhibia_catalog")]
        Redis[("Redis 7\nCheck-in Locks (SETNX)")]
        RMQ[("RabbitMQ 3\nxhibia.events + DLX/DLQ")]
    end

    subgraph Observability["Observability & Local Mail"]
        Prom["Prometheus (:9090)"]
        Graf["Grafana (:3000)"]
        Mail["Mailpit SMTP (:1025 / UI :8025)"]
    end

    Auth --> PG
    Event --> PG
    Event --> Mongo
    Ticketing --> PG
    Ticketing --> Redis
    Payment --> PG

    Ticketing -->|"ticket.issued\ncheckin.recorded"| RMQ
    RMQ -->|"manual ACK / DLQ"| Notify
    Notify -->|"QR PDF Ticket Email"| Mail

    Prom -->|"scrape /metrics (10s)"| Ticketing
    Graf --> Prom
```

For full design rules and contracts, see [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) and [`.antigravityrules`](.antigravityrules).

---

## Key Engineering Highlights

- **Polyglot Microservices with Strict Data Isolation:** Laravel 13 (`auth-service`, `event-service`), Go 1.24 (`ticketing-service`), Python 3.12 (`payment-service`, `notification-worker`), Vue 3 (`web-portal`), and Tauri v2 / Rust (`kiosk-app`). Each service connects only to its own database; cross-service calls happen strictly over REST, gRPC, or RabbitMQ.
- **Stateless RS256 JWT & RBAC:** `auth-service` signs short-lived access tokens with an RSA private key and rotates refresh tokens inside DB transactions. Downstream services fetch and cache `/api/v1/auth/public-key` to verify tokens locally without calling `auth-service` per request across five roles (`super_admin`, `organizer`, `exhibitor`, `visitor`, `kiosk`).
- **Defense-in-Depth Multi-Tenancy (PostgreSQL RLS):** `event-service` enforces `event_id` isolation at both application middleware and PostgreSQL Row-Level Security (`FORCE ROW LEVEL SECURITY` via a dedicated `NOBYPASSRLS` role `xhibia_event_app` and transaction-scoped `SET LOCAL app.current_event_id`).
- **Hybrid Relational + Document Storage:** Structured event and exhibitor records live in PostgreSQL (`xhibia_event`), while schemaless exhibitor product catalogs with industry-specific attributes (electronics voltage/IP rating, textile fabric/sizes, etc.) live in MongoDB (`xhibia_catalog`).
- **Headless External Event API:** Organizers can issue `evt_live_...` API keys (stored as SHA-256 hashes, shown once) for external event websites to fetch approved exhibitors and products via `X-Event-API-Key`.
- **High-Concurrency Ticketing & Double-Scan Protection:** Ticket quota allocation uses PostgreSQL `SELECT ... FOR UPDATE` row locks with compensating quota release if payment fails. Kiosk check-in uses Redis `SETNX` locks + completion markers ahead of PostgreSQL so simultaneous or repeated QR scans return `409 Conflict` deterministically.
- **gRPC + Idempotent Payments:** `ticketing-service` communicates with `payment-service` over gRPC (`proto/payment.proto`) on port `50051`. Payment intents are deduplicated by `idempotency_key`, and state transitions (`pending` -> `paid` / `failed`) use row-level locks (`SELECT ... FOR UPDATE`).
- **Reliable Async Notifications (DLX/DLQ):** `notification-worker` consumes `ticket.issued` events from RabbitMQ with manual ACK, generates a scannable QR PDF pass, delivers it over SMTP, and routes malformed payloads to `notification.ticket_issued.dlq`.
- **Observability & Kubernetes Autoscaling:** `ticketing-service` exposes internal Prometheus metrics (`/metrics`) scraped into auto-provisioned Grafana dashboards. `infra/k8s/` provides Kustomize-ready manifests with a `HorizontalPodAutoscaler` (`autoscaling/v2`, 2–10 replicas at 70% CPU) targeting `ticketing-service` for peak ticket drops and exhibition-morning gate surges.

---

## Services & Local Endpoints

| Component | Stack | Internal Port | Host URL (Docker Compose) |
| :--- | :--- | :--- | :--- |
| `api-gateway` | Nginx | `80` | `http://localhost:8080` |
| `web-portal` | Vue 3 + Vite + Nginx | `80` | Served at `http://localhost:8080` |
| `auth-service` | Laravel 13 + FrankenPHP | `8001` | Internal (`http://localhost:8080/api/v1/auth/*`) |
| `event-service` | Laravel 13 + FrankenPHP | `8002` | Internal (`http://localhost:8080/api/v1/events/*`, `/exhibitors/*`) |
| `ticketing-service` | Go 1.24 + Chi | `8003` | Internal (`http://localhost:8080/api/v1/tickets/*`, `/checkin/*`) |
| `payment-service` | FastAPI + async gRPC | `8004` / `50051` | Internal (`http://localhost:8080/api/v1/payments/*`) |
| `notification-worker` | Python `aio-pika` | `8005` (`/health`) | Internal RabbitMQ consumer |
| `mailpit` | Local SMTP Catcher | `1025` / `8025` | `http://localhost:8025` |
| `prometheus` | Prometheus v3 | `9090` | `http://localhost:9090` |
| `grafana` | Grafana 11 | `3000` | `http://localhost:3000` |
| `rabbitmq` | RabbitMQ Management | `5672` / `15672` | `http://localhost:15672` |
| `kiosk-app` | Tauri v2 + Vue 3 | Host `:1420` | Run natively on host (not containerized) |

---

## Quick Start

### 1. Configure Environment & Start the Platform

```bash
cp .env.example .env
docker compose up -d --build
```

Wait until all services report `healthy` (`docker compose ps`), then access:

- **Web Portal & API Gateway:** `http://localhost:8080`
  - Default super admin (configurable in `.env`): `admin@xhibia.local` / `change_me_super_admin_password`
  - Dummy payment checkout cards: `4242` succeeds (`PAID`), `0000` fails (`FAILED`)
- **Mailpit (Captured Ticket PDF Emails):** `http://localhost:8025`
- **Grafana (Pre-provisioned Ticketing Dashboard):** `http://localhost:3000` (`admin` / `GRAFANA_ADMIN_PASSWORD` from `.env`)
- **Prometheus (Scrape Targets & PromQL):** `http://localhost:9090`
- **RabbitMQ Management UI:** `http://localhost:15672`

### 2. Run the On-Site Check-in Kiosk (`apps/kiosk-app`)

The kiosk app runs natively on the operator workstation/tablet and connects to the API Gateway:

```bash
cd apps/kiosk-app
cp .env.example .env
npm install

# Browser preview mode (falls back to PDF download on Print)
npm run dev

# Native Tauri v2 desktop shell (spools A6 badge PDFs via Rust to OS temp/xhibia-badges/)
npm run tauri:dev
```

---

## Kubernetes Deployment (`infra/k8s/`)

Kustomize-ready manifests for MicroK8s, k3s, or managed Kubernetes clusters live in [`infra/k8s/`](infra/k8s/):

```bash
# Render & verify manifests locally
kubectl kustomize infra/k8s

# Replace placeholder values in 02-secrets.example.yaml via your secrets manager / overlay, then apply:
kubectl apply -k infra/k8s
```

Key manifests:
- [`00-namespace.yaml`](infra/k8s/00-namespace.yaml) — `xhibia` namespace
- [`01-configmap.yaml`](infra/k8s/01-configmap.yaml) & [`02-secrets.example.yaml`](infra/k8s/02-secrets.example.yaml) — Shared non-secret config, PostgreSQL init SQL, and secret template
- [`10-stateful-infra.yaml`](infra/k8s/10-stateful-infra.yaml) — StatefulSets, headless Services, and PVCs for PostgreSQL, MongoDB, Redis, and RabbitMQ
- [`20-services.yaml`](infra/k8s/20-services.yaml) — Deployments, ClusterIP Services, `/health` liveness/readiness probes, and resource requests/limits
- [`30-hpa-ticketing.yaml`](infra/k8s/30-hpa-ticketing.yaml) — `autoscaling/v2` HPA scaling `ticketing-service` from 2 to 10 replicas at 70% CPU
- [`40-ingress.yaml`](infra/k8s/40-ingress.yaml) — Nginx Ingress routing `/api/v1/*` and `/` (keeping `/metrics` internal)

---

## Running Tests

```bash
# Go — ticketing-service (with race detector)
cd services/ticketing-service && go test -race ./...

# Laravel — auth-service & event-service (including PostgreSQL RLS & MongoDB tests)
docker compose exec auth-service php artisan test
docker compose exec event-service php artisan test

# Python — payment-service & notification-worker
cd services/payment-service && pytest
cd services/notification-worker && pytest

# Frontend & Tauri Rust backend
cd apps/web-portal && npm run build
cd apps/kiosk-app && npm run build && (cd src-tauri && cargo test)
```

### Load Testing & Benchmarks

A k6 load testing suite (`ticket-spike.js` and `checkin-storm.js`) lives in [`infra/load-tests/`](infra/load-tests/README.md) and runs against the Docker Compose stack via `grafana/k6:0.55.0`.

Recorded local smoke benchmarks (`--vus 10 --duration 15s`, reconciled 1:1 against Prometheus counters):
- **Ticket Purchase Spike:** `2,650` tickets issued at `170.64 req/s`, `19.64ms` p95 latency, `0%` request failure.
- **Kiosk Check-in Storm:** `100/100` atomic `200 OK` check-ins with `2,620` concurrent duplicates blocked (`409 Conflict` via Redis `SETNX`) at `5.94ms` p95 latency and `0` unexpected errors.

See [`infra/load-tests/README.md`](infra/load-tests/README.md) for full run commands and Prometheus verification details.

---

## Repository Layout

```text
xhibia/
├── .antigravityrules               # Engineering, security, and stack standards
├── .env.example                    # Root Docker Compose environment template
├── docker-compose.yml              # Full local stack + Prometheus & Grafana
├── docs/ARCHITECTURE.md            # Detailed architecture specification
├── proto/payment.proto             # Shared gRPC contract (Go client <-> Python server)
├── infra/
│   ├── gateway/nginx.conf          # Nginx API Gateway & CORS configuration
│   ├── load-tests/                 # k6 load tests (ticket spike & check-in storm)
│   ├── monitoring/                 # Prometheus config + Grafana datasource & dashboards
│   ├── postgres/init-databases.sql # Isolated DB + NOBYPASSRLS role bootstrap
│   └── k8s/                        # Kustomize manifests + Ticketing HPA + Ingress
├── services/
│   ├── auth-service/               # Laravel 13 (RS256 JWT + RBAC)
│   ├── event-service/              # Laravel 13 (PostgreSQL RLS + MongoDB Catalog)
│   ├── ticketing-service/          # Go 1.24 (Quota Locks + Redis Check-in + Prometheus)
│   ├── payment-service/            # FastAPI + async gRPC (Idempotent Payments)
│   └── notification-worker/        # Python RabbitMQ Consumer (QR PDF + SMTP + DLQ)
└── apps/
    ├── web-portal/                 # Vue 3 + TypeScript + Pinia + Tailwind CSS
    └── kiosk-app/                  # Tauri v2 (Rust) + Vue 3 Check-in & Badge Spooler
```
