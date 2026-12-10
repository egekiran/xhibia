# Xhibia k6 Load Testing Suite

Reproducible [k6](https://k6.io/) load test scripts targeting the live Docker Compose stack through `api-gateway` (`http://localhost:8080`). No local `k6` installation is required — both scenarios run via the `grafana/k6:0.55.0` container image.

---

## Files

- [`lib/setup.js`](lib/setup.js) — Shared bootstrap helper. Reads `BASE_URL` (defaults to `http://host.docker.internal:8080`), `SUPER_ADMIN_EMAIL`, and `SUPER_ADMIN_PASSWORD` from k6 `__ENV`, authenticates via `POST /api/v1/auth/login`, creates and publishes an isolated load-test event, and creates a free ticket type with a quota of `50,000`.
- [`ticket-spike.js`](ticket-spike.js) — **Ticket Purchase Spike.** Ramps from 10 to 50 VUs over 60 seconds calling `POST /api/v1/tickets/purchase` with unique `idempotency_key`s. Exercises Nginx routing, local RS256 JWT verification, PostgreSQL `SELECT ... FOR UPDATE` quota locking, QR HMAC generation, and RabbitMQ publishing (`ticket.issued`).
  - Thresholds: `http_req_failed < 1%`, `http_req_duration p(95) < 500ms`.
- [`checkin-storm.js`](checkin-storm.js) — **Kiosk Check-in Storm.** Pre-purchases 100 free tickets during `setup()`, then ramps to 30 VUs for 45 seconds hitting `POST /api/v1/checkin/scan` with intentional concurrent and repeated scans against the same QR pool. Verifies Redis `SETNX` double-scan protection and PostgreSQL check-in atomicity.
  - Custom metrics & thresholds: `checkin_unexpected_error == 0`, `checkin_200_ok > 0`, `checkin_409_duplicate > 0`.

---

## Prerequisites

1. The Docker Compose stack is running and healthy (`docker compose up -d`).
2. Root `.env` contains `SUPER_ADMIN_EMAIL` and `SUPER_ADMIN_PASSWORD` matching the seeded `auth-service` super admin account.

---

## Running via Docker (`grafana/k6:0.55.0`)

Run from the repository root so `--env-file .env` and the volume mount resolve cleanly.

### Full Scenarios

```bash
# Scenario 1: Ticket Purchase Spike (10 -> 50 VUs over 60s)
docker run --rm \
  --add-host=host.docker.internal:host-gateway \
  --env-file .env \
  -v "$(pwd)/infra/load-tests:/scripts:ro" \
  grafana/k6:0.55.0 run /scripts/ticket-spike.js

# Scenario 2: Kiosk Check-in Storm (30 VUs over 45s)
docker run --rm \
  --add-host=host.docker.internal:host-gateway \
  --env-file .env \
  -v "$(pwd)/infra/load-tests:/scripts:ro" \
  grafana/k6:0.55.0 run /scripts/checkin-storm.js
```

### Quick Smoke Tests (10 VUs, 15s)

```bash
docker run --rm \
  --add-host=host.docker.internal:host-gateway \
  --env-file .env \
  -v "$(pwd)/infra/load-tests:/scripts:ro" \
  grafana/k6:0.55.0 run --vus 10 --duration 15s /scripts/ticket-spike.js

docker run --rm \
  --add-host=host.docker.internal:host-gateway \
  --env-file .env \
  -v "$(pwd)/infra/load-tests:/scripts:ro" \
  grafana/k6:0.55.0 run --vus 10 --duration 15s /scripts/checkin-storm.js
```

To target a different gateway URL, pass `-e BASE_URL=http://<host>:<port>`.

---

## Recorded Smoke Test Benchmarks

Measured on a single local Docker Desktop host (`--vus 10 --duration 15s`, `grafana/k6:0.55.0`) against the full local stack (`api-gateway` -> `ticketing-service` -> PostgreSQL 16 + Redis 7 + RabbitMQ 3):

| Scenario | Throughput | Outcomes | Latency | Error Rate |
| :--- | :--- | :--- | :--- | :--- |
| `ticket-spike.js` | `170.64 req/s` | `2,650` tickets issued (`5,300/5,300` checks passed) | `med: 2.80ms`, `p(95): 19.64ms` | `0.00%` (`0 / 2,653`) |
| `checkin-storm.js` | `180.19 req/s` (`167.23/s` dupes) | `100 / 100` atomic `200 OK` check-ins, `2,620` Redis-blocked `409 Conflict` duplicates | `med: 3.45ms`, `p(95): 5.94ms` | `0` unexpected errors |

### Prometheus Counter Reconciliation

Verified immediately after both runs via `GET http://localhost:9090/api/v1/query`:

- `xhibia_tickets_issued_total{type="free"}`: **`2750`** (`2,650` from `ticket-spike.js` + `100` pre-purchased by `checkin-storm.js`)
- `xhibia_checkin_scans_total{result="success"}`: **`100`** (exact 1:1 match with `checkin_200_ok` — zero double check-ins under concurrent scans)
- `xhibia_checkin_scans_total{result="duplicate"}`: **`2620`** (exact 1:1 match with `checkin_409_duplicate`)
- `xhibia_checkin_scans_total{result="invalid"}`: **`0`**

Live graphs for these counters and route-level P95 latency are visible in Grafana at `http://localhost:3000` (`Xhibia — Ticketing & Check-in Observability`).
