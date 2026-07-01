package postgres

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/sylam/quantix-global-home-test/internal/domain"
	"github.com/sylam/quantix-global-home-test/internal/service"
)

func integrationStore(t *testing.T) (*Store, *pgxpool.Pool) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	sql, err := os.ReadFile("../../migrations/001_init.sql")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conn.Conn().Config().DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	if _, err = conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public;`); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	if _, err = conn.Exec(ctx, `CREATE TABLE schema_migrations (
		version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now()
	); INSERT INTO schema_migrations(version) VALUES (1);`); err != nil {
		t.Fatal(err)
	}
	conn.Release()
	return New(pool), pool
}

func TestConcurrentBookingNeverOversells(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	event, err := store.CreateEvent(ctx, service.CreateEventInput{
		Name: "Resident Evil", Description: "Well come back to Raccoon City",
		DateTime: time.Now().Add(time.Hour), TotalTickets: 10, TicketPrice: 2500,
	})
	if err != nil {
		t.Fatal(err)
	}
	userID := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	var successes atomic.Int64
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.CreateBooking(ctx, event.ID, userID, 1, 15*time.Minute); err == nil {
				successes.Add(1)
			} else if err != domain.ErrInsufficientTickets {
				t.Errorf("unexpected booking error: %v", err)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 10 {
		t.Fatalf("successful bookings = %d, want 10", successes.Load())
	}
	var reserved, bookingQuantity int
	if err = pool.QueryRow(ctx, `SELECT reserved_tickets FROM events WHERE id=$1`, event.ID).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if err = pool.QueryRow(ctx, `SELECT COALESCE(sum(quantity),0) FROM bookings WHERE event_id=$1 AND status <> 'CANCELLED'`, event.ID).Scan(&bookingQuantity); err != nil {
		t.Fatal(err)
	}
	if reserved != 10 || bookingQuantity != 10 {
		t.Fatalf("reserved=%d booking quantity=%d, want both 10", reserved, bookingQuantity)
	}
}

func TestConcurrentCancelAndPaymentHasOneTerminalState(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	event, err := store.CreateEvent(ctx, service.CreateEventInput{
		Name: "Resident Evil", Description: "Well come back to Raccoon City",
		DateTime: time.Now().Add(time.Hour), TotalTickets: 1, TicketPrice: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	booking, err := store.CreateBooking(ctx, event.ID,
		uuid.MustParse("11111111-1111-4111-8111-111111111111"), 1, 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = store.CancelBooking(ctx, booking.ID) }()
	go func() { defer wg.Done(); _, _ = store.CompletePayment(ctx, booking.ID) }()
	wg.Wait()
	final, err := store.GetBooking(ctx, booking.ID)
	if err != nil {
		t.Fatal(err)
	}
	var reserved int
	if err = pool.QueryRow(ctx, `SELECT reserved_tickets FROM events WHERE id=$1`, event.ID).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if final.Status == domain.BookingCancelled && reserved != 0 {
		t.Fatalf("cancelled booking left %d reserved tickets", reserved)
	}
	if final.Status == domain.BookingConfirmed && reserved != 1 {
		t.Fatalf("confirmed booking left %d reserved tickets", reserved)
	}
}

func TestExpireBookingsReleasesInventory(t *testing.T) {
	store, pool := integrationStore(t)
	ctx := context.Background()
	event, err := store.CreateEvent(ctx, service.CreateEventInput{
		Name: "Resident Evil", Description: "Well come back to Raccoon City",
		DateTime: time.Now().Add(time.Hour), TotalTickets: 3, TicketPrice: 100,
	})
	if err != nil {
		t.Fatal(err)
	}
	booking, err := store.CreateBooking(ctx, event.ID,
		uuid.MustParse("11111111-1111-4111-8111-111111111111"), 2, -time.Second)
	if err != nil {
		t.Fatal(err)
	}
	count, err := store.ExpireBookings(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expired count = %d, want 1", count)
	}
	final, err := store.GetBooking(ctx, booking.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != domain.BookingCancelled {
		t.Fatalf("status = %s, want CANCELLED", final.Status)
	}
	var reserved int
	if err = pool.QueryRow(ctx, `SELECT reserved_tickets FROM events WHERE id=$1`, event.ID).Scan(&reserved); err != nil {
		t.Fatal(err)
	}
	if reserved != 0 {
		t.Fatalf("reserved tickets = %d, want 0", reserved)
	}
}
