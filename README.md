# Event Ticket Booking API

A transaction-safe ticket booking service written in Go. It uses PostgreSQL for
both durable storage and asynchronous payment jobs, with no external broker
required.

## Run it

Requirements: Docker with Docker Compose.

```bash
docker compose up --build
```

The API starts at `http://localhost:8080`. Migrations and seed data are applied
automatically. To stop it:

```bash
docker compose down
```

Two users are seeded for mocked authentication:

| Name | `X-User-ID` |
|---|---|
| Leon Kennedy | `11111111-1111-4111-8111-111111111111` |
| Ada Wong | `22222222-2222-4222-8222-222222222222` |

Every booking read or mutation requires the owning user's `X-User-ID`. Access
to another user's booking returns `404` to avoid disclosing its existence.

## Try the API

Create an event (prices are integer minor units, so `2500` means 25.00 in a
two-decimal currency):

```bash
curl -sS -X POST http://localhost:8080/events \
  -H 'Content-Type: application/json' \
  -d '{
    "name": "Resident Evil",
    "description": "Well come back to Raccoon City",
    "date_time": "2030-12-01T19:30:00Z",
    "total_tickets": 100,
    "ticket_price": 2500
  }'
```

Reserve tickets, replacing `EVENT_ID` with the returned ID:

```bash
curl -sS -X POST http://localhost:8080/events/EVENT_ID/bookings \
  -H 'Content-Type: application/json' \
  -H 'X-User-ID: 11111111-1111-4111-8111-111111111111' \
  -d '{"quantity": 2}'
```

The booking starts as `PENDING` and holds inventory for 15 minutes. The worker
asynchronously consumes its payment job and records `payment_queued_at`. Simulate
a successful payment:

```bash
curl -sS -X POST http://localhost:8080/bookings/BOOKING_ID/payment/complete \
  -H 'X-User-ID: 11111111-1111-4111-8111-111111111111'
```

Or cancel a pending booking:

```bash
curl -sS -X POST http://localhost:8080/bookings/BOOKING_ID/cancel \
  -H 'X-User-ID: 11111111-1111-4111-8111-111111111111'
```

Get event statistics:

```bash
curl -sS http://localhost:8080/events/EVENT_ID/statistics
```

`total_tickets_sold` and `estimated_revenue` include `CONFIRMED` bookings only.
Revenue uses the unit-price snapshot captured when each booking was made.

## API

| Method | Path | Description |
|---|---|---|
| `POST` | `/events` | Create an event |
| `GET` | `/events/{id}` | Get an event |
| `PATCH` | `/events/{id}` | Update an event |
| `DELETE` | `/events/{id}` | Delete an event without active bookings |
| `POST` | `/events/{id}/bookings` | Reserve tickets |
| `GET` | `/bookings/{id}` | Get an owned booking |
| `POST` | `/bookings/{id}/cancel` | Cancel a pending booking |
| `POST` | `/bookings/{id}/payment/complete` | Confirm payment |
| `GET` | `/events/{id}/statistics` | Confirmed sales and revenue |
| `GET` | `/healthz` | Process liveness |
| `GET` | `/readyz` | Database readiness |

Errors have one stable shape:

```json
{
  "error": {
    "code": "conflict",
    "message": "insufficient tickets"
  }
}
```

Malformed input returns `400`, semantic validation returns `422`, missing
resources return `404`, and invalid state transitions or insufficient inventory
return `409`.

## Why it cannot oversell

Booking creation performs this conditional update inside a transaction:

```sql
UPDATE events
SET reserved_tickets = reserved_tickets + $quantity
WHERE id = $event_id
  AND reserved_tickets + $quantity <= total_tickets
RETURNING ticket_price;
```

PostgreSQL serializes concurrent updates to the same event row. After waiting
for the current updater, each contender re-evaluates the `WHERE` clause against
the latest committed value. A booking is inserted only when this update returns
a row, and its payment job is inserted in the same transaction. Any later
failure rolls back the inventory increment as well.

Cancellation, expiration, and payment confirmation lock the booking row with
`FOR UPDATE`. This ensures only one competing transition wins:

- `PENDING -> CONFIRMED` keeps the reserved inventory.
- `PENDING -> CANCELLED` releases inventory exactly once.
- `CONFIRMED` bookings cannot be cancelled because refunds are out of scope.
- Repeated cancellation or confirmation of the same final state is idempotent.

The worker claims payment jobs and expired bookings in bounded batches using
`FOR UPDATE SKIP LOCKED`, allowing multiple workers to run without duplicate
processing or blocking one another. The database clock determines expiry.

## Development and tests

Run fast tests and static analysis:

```bash
go test ./...
go test -race ./...
go vet ./...
```

PostgreSQL integration tests are opt-in because they reset the target database's
`public` schema. Start a disposable database and run:

```bash
docker compose up -d postgres
TEST_DATABASE_URL='postgres://ticket:ticket@localhost:5432/ticket_booking?sslmode=disable' \
  go test -race ./internal/postgres -run 'TestConcurrent'
```

The concurrency test launches 30 simultaneous attempts for 10 tickets and
asserts exactly 10 reservations, with the event counter equal to the sum of all
non-cancelled bookings. A second test races cancellation against confirmation
and verifies inventory matches the single resulting terminal state.

Useful Make targets are `make test`, `make test-race`, `make run`, `make logs`,
and `make down`. Local configuration keys are documented in `.env.example`.

## Project layout

```text
cmd/api         HTTP server
cmd/worker      payment and expiration worker
cmd/migrate     versioned migration runner
internal/httpapi
internal/postgres
internal/service
internal/domain
migrations
```
