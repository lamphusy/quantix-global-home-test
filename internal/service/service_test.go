package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sylam/quantix-global-home-test/internal/domain"
)

type fakeStore struct {
	booking      domain.Booking
	createErr    error
	cancelErr    error
	paymentErr   error
	createQty    int
	createHold   time.Duration
	cancelCalls  int
	paymentCalls int
}

func (f *fakeStore) CreateBooking(_ context.Context, _, _ uuid.UUID, qty int, hold time.Duration) (domain.Booking, error) {
	f.createQty, f.createHold = qty, hold
	return f.booking, f.createErr
}
func (f *fakeStore) CancelBooking(context.Context, uuid.UUID) (domain.Booking, error) {
	f.cancelCalls++
	return f.booking, f.cancelErr
}
func (f *fakeStore) CompletePayment(context.Context, uuid.UUID) (domain.Booking, error) {
	f.paymentCalls++
	return f.booking, f.paymentErr
}
func (*fakeStore) CreateEvent(context.Context, CreateEventInput) (domain.Event, error) {
	return domain.Event{}, nil
}
func (*fakeStore) GetEvent(context.Context, uuid.UUID) (domain.Event, error) {
	return domain.Event{}, nil
}
func (*fakeStore) UpdateEvent(context.Context, uuid.UUID, UpdateEventInput) (domain.Event, error) {
	return domain.Event{}, nil
}
func (*fakeStore) DeleteEvent(context.Context, uuid.UUID) error        { return nil }
func (*fakeStore) UserExists(context.Context, uuid.UUID) (bool, error) { return true, nil }
func (*fakeStore) GetBooking(context.Context, uuid.UUID) (domain.Booking, error) {
	return domain.Booking{}, nil
}
func (*fakeStore) Statistics(context.Context, uuid.UUID) (domain.EventStatistics, error) {
	return domain.EventStatistics{}, nil
}
func (*fakeStore) ExpireBookings(context.Context, int) (int, error)     { return 0, nil }
func (*fakeStore) ProcessPaymentJobs(context.Context, int) (int, error) { return 0, nil }
func (*fakeStore) Ping(context.Context) error                           { return nil }

func TestCreateBookingReservesWithConfiguredHold(t *testing.T) {
	want := domain.Booking{ID: uuid.New(), Status: domain.BookingPending, Quantity: 2}
	store := &fakeStore{booking: want}
	svc := New(store, 15*time.Minute)

	got, err := svc.CreateBooking(context.Background(), uuid.New(), uuid.New(), 2)
	if err != nil {
		t.Fatalf("CreateBooking() error = %v", err)
	}
	if got.ID != want.ID {
		t.Fatalf("booking ID = %v, want %v", got.ID, want.ID)
	}
	if store.createQty != 2 {
		t.Fatalf("quantity = %d, want 2", store.createQty)
	}
	if store.createHold != 15*time.Minute {
		t.Fatalf("hold = %v, want 15m", store.createHold)
	}
}

func TestCreateBookingPropagatesInsufficientTickets(t *testing.T) {
	store := &fakeStore{createErr: domain.ErrInsufficientTickets}
	svc := New(store, 15*time.Minute)
	_, err := svc.CreateBooking(context.Background(), uuid.New(), uuid.New(), 20)
	if !errors.Is(err, domain.ErrInsufficientTickets) {
		t.Fatalf("error = %v, want ErrInsufficientTickets", err)
	}
}

func TestCancelBookingIsIdempotentAtStoreBoundary(t *testing.T) {
	cancelled := domain.Booking{ID: uuid.New(), Status: domain.BookingCancelled}
	store := &fakeStore{booking: cancelled}
	svc := New(store, time.Minute)
	for range 2 {
		got, err := svc.CancelBooking(context.Background(), cancelled.ID)
		if err != nil {
			t.Fatalf("CancelBooking() error = %v", err)
		}
		if got.Status != domain.BookingCancelled {
			t.Fatalf("status = %s", got.Status)
		}
	}
	if store.cancelCalls != 2 {
		t.Fatalf("calls = %d, want 2", store.cancelCalls)
	}
}

func TestCompletePaymentReturnsConfirmedBooking(t *testing.T) {
	confirmed := domain.Booking{ID: uuid.New(), Status: domain.BookingConfirmed}
	store := &fakeStore{booking: confirmed}
	got, err := New(store, time.Minute).CompletePayment(context.Background(), confirmed.ID)
	if err != nil {
		t.Fatalf("CompletePayment() error = %v", err)
	}
	if got.Status != domain.BookingConfirmed {
		t.Fatalf("status = %s, want CONFIRMED", got.Status)
	}
}

func TestCompletePaymentRejectsExpiredBooking(t *testing.T) {
	store := &fakeStore{paymentErr: domain.ErrBookingExpired}
	_, err := New(store, time.Minute).CompletePayment(context.Background(), uuid.New())
	if !errors.Is(err, domain.ErrBookingExpired) {
		t.Fatalf("error = %v, want ErrBookingExpired", err)
	}
}
