package domain

import (
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrNotFound              = errors.New("resource not found")
	ErrInsufficientTickets   = errors.New("insufficient tickets")
	ErrInvalidCapacity       = errors.New("capacity is below reserved tickets")
	ErrEventHasBookings      = errors.New("event has active bookings")
	ErrBookingNotPending     = errors.New("booking is not pending")
	ErrBookingExpired        = errors.New("booking has expired")
	ErrConfirmedCancellation = errors.New("confirmed bookings cannot be cancelled")
)

type BookingStatus string

const (
	BookingPending   BookingStatus = "PENDING"
	BookingConfirmed BookingStatus = "CONFIRMED"
	BookingCancelled BookingStatus = "CANCELLED"
)

type Event struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Description     string    `json:"description"`
	DateTime        time.Time `json:"date_time"`
	TotalTickets    int       `json:"total_tickets"`
	ReservedTickets int       `json:"reserved_tickets"`
	TicketPrice     int64     `json:"ticket_price"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type User struct {
	ID    uuid.UUID `json:"id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

type Booking struct {
	ID              uuid.UUID     `json:"id"`
	EventID         uuid.UUID     `json:"event_id"`
	UserID          uuid.UUID     `json:"user_id"`
	Quantity        int           `json:"quantity"`
	Status          BookingStatus `json:"status"`
	UnitPrice       int64         `json:"unit_price"`
	ExpiresAt       time.Time     `json:"expires_at"`
	PaymentQueuedAt *time.Time    `json:"payment_queued_at,omitempty"`
	ConfirmedAt     *time.Time    `json:"confirmed_at,omitempty"`
	CancelledAt     *time.Time    `json:"cancelled_at,omitempty"`
	CreatedAt       time.Time     `json:"created_at"`
	UpdatedAt       time.Time     `json:"updated_at"`
}

type EventStatistics struct {
	EventID          uuid.UUID `json:"event_id"`
	TotalTicketsSold int64     `json:"total_tickets_sold"`
	EstimatedRevenue int64     `json:"estimated_revenue"`
}
