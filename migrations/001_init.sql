CREATE EXTENSION IF NOT EXISTS pgcrypto;

CREATE TABLE events (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    description text NOT NULL DEFAULT '',
    date_time timestamptz NOT NULL,
    total_tickets integer NOT NULL CHECK (total_tickets > 0),
    reserved_tickets integer NOT NULL DEFAULT 0,
    ticket_price bigint NOT NULL CHECK (ticket_price >= 0),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CHECK (reserved_tickets >= 0 AND reserved_tickets <= total_tickets)
);

CREATE TABLE users (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    name text NOT NULL CHECK (length(btrim(name)) > 0),
    email text NOT NULL UNIQUE CHECK (position('@' in email) > 1),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE TYPE booking_status AS ENUM ('PENDING', 'CONFIRMED', 'CANCELLED');

CREATE TABLE bookings (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    event_id uuid NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id),
    quantity integer NOT NULL CHECK (quantity > 0),
    status booking_status NOT NULL DEFAULT 'PENDING',
    unit_price bigint NOT NULL CHECK (unit_price >= 0),
    expires_at timestamptz NOT NULL,
    payment_queued_at timestamptz,
    confirmed_at timestamptz,
    cancelled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TYPE job_status AS ENUM ('READY', 'PROCESSING', 'DONE', 'FAILED');

CREATE TABLE payment_jobs (
    id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    booking_id uuid NOT NULL UNIQUE REFERENCES bookings(id) ON DELETE CASCADE,
    status job_status NOT NULL DEFAULT 'READY',
    attempts integer NOT NULL DEFAULT 0,
    available_at timestamptz NOT NULL DEFAULT now(),
    claimed_at timestamptz,
    last_error text,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX idx_bookings_event_status ON bookings(event_id, status);
CREATE INDEX idx_bookings_pending_expiry ON bookings(expires_at) WHERE status = 'PENDING';
CREATE INDEX idx_bookings_user_created ON bookings(user_id, created_at DESC);
CREATE INDEX idx_payment_jobs_claimable ON payment_jobs(status, available_at)
    WHERE status IN ('READY', 'FAILED');

INSERT INTO users (id, name, email) VALUES
    ('11111111-1111-4111-8111-111111111111', 'Leon Kennedy', 'leon.kennedy@example.com'),
    ('22222222-2222-4222-8222-222222222222', 'Ada Wong', 'ada.wong@example.com')
ON CONFLICT DO NOTHING;
