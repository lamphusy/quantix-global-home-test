package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sylam/quantix-global-home-test/internal/domain"
	"github.com/sylam/quantix-global-home-test/internal/service"
)

type Store struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Store             { return &Store{pool: pool} }
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

const eventColumns = `id, name, description, date_time, total_tickets, reserved_tickets,
	ticket_price, created_at, updated_at`

func scanEvent(row pgx.Row) (domain.Event, error) {
	var e domain.Event
	err := row.Scan(&e.ID, &e.Name, &e.Description, &e.DateTime, &e.TotalTickets,
		&e.ReservedTickets, &e.TicketPrice, &e.CreatedAt, &e.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return e, domain.ErrNotFound
	}
	return e, err
}

func (s *Store) CreateEvent(ctx context.Context, in service.CreateEventInput) (domain.Event, error) {
	return scanEvent(s.pool.QueryRow(ctx, `INSERT INTO events
		(name, description, date_time, total_tickets, ticket_price)
		VALUES ($1,$2,$3,$4,$5) RETURNING `+eventColumns,
		in.Name, in.Description, in.DateTime, in.TotalTickets, in.TicketPrice))
}

func (s *Store) GetEvent(ctx context.Context, id uuid.UUID) (domain.Event, error) {
	return scanEvent(s.pool.QueryRow(ctx, `SELECT `+eventColumns+` FROM events WHERE id=$1`, id))
}

func (s *Store) UpdateEvent(ctx context.Context, id uuid.UUID, in service.UpdateEventInput) (domain.Event, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.Event{}, err
	}
	defer tx.Rollback(ctx)

	var current domain.Event
	current, err = scanEvent(tx.QueryRow(ctx, `SELECT `+eventColumns+` FROM events WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return current, err
	}
	if in.Name != nil {
		current.Name = *in.Name
	}
	if in.Description != nil {
		current.Description = *in.Description
	}
	if in.DateTime != nil {
		current.DateTime = *in.DateTime
	}
	if in.TotalTickets != nil {
		if *in.TotalTickets < current.ReservedTickets {
			return current, domain.ErrInvalidCapacity
		}
		current.TotalTickets = *in.TotalTickets
	}
	if in.TicketPrice != nil {
		current.TicketPrice = *in.TicketPrice
	}

	current, err = scanEvent(tx.QueryRow(ctx, `UPDATE events SET name=$2, description=$3,
		date_time=$4, total_tickets=$5, ticket_price=$6, updated_at=now()
		WHERE id=$1 RETURNING `+eventColumns, id, current.Name, current.Description,
		current.DateTime, current.TotalTickets, current.TicketPrice))
	if err != nil {
		return current, err
	}
	return current, tx.Commit(ctx)
}

func (s *Store) DeleteEvent(ctx context.Context, id uuid.UUID) error {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE id=$1 FOR UPDATE)`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return domain.ErrNotFound
	}
	var active bool
	if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM bookings WHERE event_id=$1 AND status <> 'CANCELLED')`, id).Scan(&active); err != nil {
		return err
	}
	if active {
		return domain.ErrEventHasBookings
	}
	tag, err := tx.Exec(ctx, `DELETE FROM events WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit(ctx)
}

func (s *Store) UserExists(ctx context.Context, id uuid.UUID) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1)`, id).Scan(&ok)
	return ok, err
}

const bookingColumns = `id, event_id, user_id, quantity, status, unit_price, expires_at,
	payment_queued_at, confirmed_at, cancelled_at, created_at, updated_at`

func scanBooking(row pgx.Row) (domain.Booking, error) {
	var b domain.Booking
	err := row.Scan(&b.ID, &b.EventID, &b.UserID, &b.Quantity, &b.Status, &b.UnitPrice,
		&b.ExpiresAt, &b.PaymentQueuedAt, &b.ConfirmedAt, &b.CancelledAt, &b.CreatedAt, &b.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return b, domain.ErrNotFound
	}
	return b, err
}

func (s *Store) CreateBooking(ctx context.Context, eventID, userID uuid.UUID, quantity int, hold time.Duration) (domain.Booking, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.Booking{}, err
	}
	defer tx.Rollback(ctx)

	var unitPrice int64
	err = tx.QueryRow(ctx, `UPDATE events SET reserved_tickets=reserved_tickets+$2, updated_at=now()
		WHERE id=$1 AND date_time > now() AND reserved_tickets+$2 <= total_tickets
		RETURNING ticket_price`, eventID, quantity).Scan(&unitPrice)
	if errors.Is(err, pgx.ErrNoRows) {
		var exists bool
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE id=$1)`, eventID).Scan(&exists); e != nil {
			return domain.Booking{}, e
		}
		if !exists {
			return domain.Booking{}, domain.ErrNotFound
		}
		return domain.Booking{}, domain.ErrInsufficientTickets
	}
	if err != nil {
		return domain.Booking{}, err
	}

	b, err := scanBooking(tx.QueryRow(ctx, `INSERT INTO bookings
		(event_id,user_id,quantity,unit_price,expires_at)
		VALUES ($1,$2,$3,$4,now()+$5::interval) RETURNING `+bookingColumns,
		eventID, userID, quantity, unitPrice, hold.String()))
	if err != nil {
		return b, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO payment_jobs (booking_id) VALUES ($1)`, b.ID); err != nil {
		return b, err
	}
	return b, tx.Commit(ctx)
}

func (s *Store) GetBooking(ctx context.Context, id uuid.UUID) (domain.Booking, error) {
	return scanBooking(s.pool.QueryRow(ctx, `SELECT `+bookingColumns+` FROM bookings WHERE id=$1`, id))
}

func (s *Store) CancelBooking(ctx context.Context, id uuid.UUID) (domain.Booking, error) {
	return s.transitionToCancelled(ctx, id, false)
}

func (s *Store) transitionToCancelled(ctx context.Context, id uuid.UUID, expiry bool) (domain.Booking, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.Booking{}, err
	}
	defer tx.Rollback(ctx)
	b, err := scanBooking(tx.QueryRow(ctx, `SELECT `+bookingColumns+` FROM bookings WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return b, err
	}
	if b.Status == domain.BookingCancelled {
		return b, tx.Commit(ctx)
	}
	if b.Status == domain.BookingConfirmed {
		return b, domain.ErrConfirmedCancellation
	}
	if expiry && b.ExpiresAt.After(time.Now()) {
		return b, domain.ErrBookingNotPending
	}

	b, err = scanBooking(tx.QueryRow(ctx, `UPDATE bookings SET status='CANCELLED',
		cancelled_at=now(), updated_at=now() WHERE id=$1 RETURNING `+bookingColumns, id))
	if err != nil {
		return b, err
	}
	if _, err = tx.Exec(ctx, `UPDATE events SET reserved_tickets=reserved_tickets-$2,
		updated_at=now() WHERE id=$1`, b.EventID, b.Quantity); err != nil {
		return b, err
	}
	if _, err = tx.Exec(ctx, `UPDATE payment_jobs SET status='DONE', updated_at=now()
		WHERE booking_id=$1 AND status <> 'DONE'`, b.ID); err != nil {
		return b, err
	}
	return b, tx.Commit(ctx)
}

func (s *Store) CompletePayment(ctx context.Context, id uuid.UUID) (domain.Booking, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return domain.Booking{}, err
	}
	defer tx.Rollback(ctx)
	b, err := scanBooking(tx.QueryRow(ctx, `SELECT `+bookingColumns+` FROM bookings WHERE id=$1 FOR UPDATE`, id))
	if err != nil {
		return b, err
	}
	if b.Status == domain.BookingConfirmed {
		return b, tx.Commit(ctx)
	}
	if b.Status != domain.BookingPending {
		return b, domain.ErrBookingNotPending
	}
	var expired bool
	if err = tx.QueryRow(ctx, `SELECT expires_at <= now() FROM bookings WHERE id=$1`, id).Scan(&expired); err != nil {
		return b, err
	}
	if expired {
		return b, domain.ErrBookingExpired
	}
	b, err = scanBooking(tx.QueryRow(ctx, `UPDATE bookings SET status='CONFIRMED',
		confirmed_at=now(), updated_at=now() WHERE id=$1 RETURNING `+bookingColumns, id))
	if err != nil {
		return b, err
	}
	if _, err = tx.Exec(ctx, `UPDATE payment_jobs SET status='DONE', updated_at=now()
		WHERE booking_id=$1`, id); err != nil {
		return b, err
	}
	return b, tx.Commit(ctx)
}

func (s *Store) Statistics(ctx context.Context, eventID uuid.UUID) (domain.EventStatistics, error) {
	var stat domain.EventStatistics
	stat.EventID = eventID
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM events WHERE id=$1)`, eventID).Scan(&exists); err != nil {
		return stat, err
	}
	if !exists {
		return stat, domain.ErrNotFound
	}
	err := s.pool.QueryRow(ctx, `SELECT COALESCE(sum(quantity),0),
		COALESCE(sum(quantity*unit_price),0) FROM bookings
		WHERE event_id=$1 AND status='CONFIRMED'`, eventID).
		Scan(&stat.TotalTicketsSold, &stat.EstimatedRevenue)
	return stat, err
}

func (s *Store) ExpireBookings(ctx context.Context, limit int) (int, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `WITH expired AS (
		SELECT id FROM bookings WHERE status='PENDING' AND expires_at <= now()
		ORDER BY expires_at FOR UPDATE SKIP LOCKED LIMIT $1
	), cancelled AS (
		UPDATE bookings b SET status='CANCELLED', cancelled_at=now(), updated_at=now()
		FROM expired x WHERE b.id=x.id
		RETURNING b.id,b.event_id,b.quantity
	)
	SELECT id,event_id,quantity FROM cancelled`, limit)
	if err != nil {
		return 0, err
	}
	type released struct {
		bookingID, eventID uuid.UUID
		quantity           int
	}
	var list []released
	for rows.Next() {
		var r released
		if err = rows.Scan(&r.bookingID, &r.eventID, &r.quantity); err != nil {
			rows.Close()
			return 0, err
		}
		list = append(list, r)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return 0, err
	}
	for _, r := range list {
		if _, err = tx.Exec(ctx, `UPDATE events SET reserved_tickets=reserved_tickets-$2, updated_at=now() WHERE id=$1`, r.eventID, r.quantity); err != nil {
			return 0, err
		}
		if _, err = tx.Exec(ctx, `UPDATE payment_jobs SET status='DONE',updated_at=now() WHERE booking_id=$1`, r.bookingID); err != nil {
			return 0, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return len(list), nil
}

func (s *Store) ProcessPaymentJobs(ctx context.Context, limit int) (int, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{})
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `WITH candidates AS (
		SELECT id FROM payment_jobs
		WHERE status IN ('READY','FAILED') AND available_at <= now()
		ORDER BY available_at FOR UPDATE SKIP LOCKED LIMIT $1
	), claimed AS (
		UPDATE payment_jobs j SET status='DONE', attempts=attempts+1, claimed_at=now(), updated_at=now()
		FROM candidates c WHERE j.id=c.id
		RETURNING j.booking_id
	)
	UPDATE bookings b SET payment_queued_at=now(), updated_at=now()
	FROM claimed c WHERE b.id=c.booking_id AND b.status='PENDING'`, limit)
	if err != nil {
		return 0, fmt.Errorf("claim payment jobs: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
