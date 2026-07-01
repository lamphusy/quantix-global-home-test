package service

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/sylam/quantix-global-home-test/internal/domain"
)

type CreateEventInput struct {
	Name, Description string
	DateTime          time.Time
	TotalTickets      int
	TicketPrice       int64
}

type UpdateEventInput struct {
	Name         *string
	Description  *string
	DateTime     *time.Time
	TotalTickets *int
	TicketPrice  *int64
}

type Store interface {
	CreateEvent(context.Context, CreateEventInput) (domain.Event, error)
	GetEvent(context.Context, uuid.UUID) (domain.Event, error)
	UpdateEvent(context.Context, uuid.UUID, UpdateEventInput) (domain.Event, error)
	DeleteEvent(context.Context, uuid.UUID) error
	UserExists(context.Context, uuid.UUID) (bool, error)
	CreateBooking(context.Context, uuid.UUID, uuid.UUID, int, time.Duration) (domain.Booking, error)
	GetBooking(context.Context, uuid.UUID) (domain.Booking, error)
	CancelBooking(context.Context, uuid.UUID) (domain.Booking, error)
	CompletePayment(context.Context, uuid.UUID) (domain.Booking, error)
	Statistics(context.Context, uuid.UUID) (domain.EventStatistics, error)
	ExpireBookings(context.Context, int) (int, error)
	ProcessPaymentJobs(context.Context, int) (int, error)
	Ping(context.Context) error
}

type Service struct {
	store        Store
	holdDuration time.Duration
}

func New(store Store, holdDuration time.Duration) *Service {
	return &Service{store: store, holdDuration: holdDuration}
}

func (s *Service) CreateEvent(ctx context.Context, in CreateEventInput) (domain.Event, error) {
	return s.store.CreateEvent(ctx, in)
}
func (s *Service) GetEvent(ctx context.Context, id uuid.UUID) (domain.Event, error) {
	return s.store.GetEvent(ctx, id)
}
func (s *Service) UpdateEvent(ctx context.Context, id uuid.UUID, in UpdateEventInput) (domain.Event, error) {
	return s.store.UpdateEvent(ctx, id, in)
}
func (s *Service) DeleteEvent(ctx context.Context, id uuid.UUID) error {
	return s.store.DeleteEvent(ctx, id)
}
func (s *Service) CreateBooking(ctx context.Context, eventID, userID uuid.UUID, quantity int) (domain.Booking, error) {
	return s.store.CreateBooking(ctx, eventID, userID, quantity, s.holdDuration)
}
func (s *Service) GetBooking(ctx context.Context, id uuid.UUID) (domain.Booking, error) {
	return s.store.GetBooking(ctx, id)
}
func (s *Service) CancelBooking(ctx context.Context, id uuid.UUID) (domain.Booking, error) {
	return s.store.CancelBooking(ctx, id)
}
func (s *Service) CompletePayment(ctx context.Context, id uuid.UUID) (domain.Booking, error) {
	return s.store.CompletePayment(ctx, id)
}
func (s *Service) Statistics(ctx context.Context, eventID uuid.UUID) (domain.EventStatistics, error) {
	return s.store.Statistics(ctx, eventID)
}
func (s *Service) UserExists(ctx context.Context, id uuid.UUID) (bool, error) {
	return s.store.UserExists(ctx, id)
}
func (s *Service) Ping(ctx context.Context) error { return s.store.Ping(ctx) }
