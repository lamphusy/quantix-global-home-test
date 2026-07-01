package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"

	"github.com/sylam/quantix-global-home-test/internal/domain"
	"github.com/sylam/quantix-global-home-test/internal/service"
)

type API struct {
	svc *service.Service
	log *slog.Logger
}

func New(svc *service.Service, log *slog.Logger) http.Handler {
	a := &API{svc: svc, log: log}
	r := chi.NewRouter()
	r.Use(middleware.RequestID, middleware.RealIP, middleware.Recoverer)
	r.Use(a.accessLog)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	r.Get("/readyz", a.ready)
	r.Post("/events", a.createEvent)
	r.Get("/events/{eventID}", a.getEvent)
	r.Patch("/events/{eventID}", a.updateEvent)
	r.Delete("/events/{eventID}", a.deleteEvent)
	r.Post("/events/{eventID}/bookings", a.createBooking)
	r.Get("/events/{eventID}/statistics", a.statistics)
	r.Get("/bookings/{bookingID}", a.getBooking)
	r.Post("/bookings/{bookingID}/cancel", a.cancelBooking)
	r.Post("/bookings/{bookingID}/payment/complete", a.completePayment)
	return r
}

func (a *API) accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		a.log.Info("request", "method", r.Method, "path", r.URL.Path,
			"request_id", middleware.GetReqID(r.Context()), "duration", time.Since(start))
	})
}

func (a *API) ready(w http.ResponseWriter, r *http.Request) {
	if err := a.svc.Ping(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "database_unavailable", "database is unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

type eventRequest struct {
	Name         *string    `json:"name"`
	Description  *string    `json:"description"`
	DateTime     *time.Time `json:"date_time"`
	TotalTickets *int       `json:"total_tickets"`
	TicketPrice  *int64     `json:"ticket_price"`
}

func validateEvent(req eventRequest, creating bool) error {
	if creating && (req.Name == nil || req.DateTime == nil || req.TotalTickets == nil || req.TicketPrice == nil) {
		return errors.New("name, date_time, total_tickets, and ticket_price are required")
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) == "" {
		return errors.New("name must not be blank")
	}
	if req.DateTime != nil && !req.DateTime.After(time.Now()) {
		return errors.New("date_time must be in the future")
	}
	if req.TotalTickets != nil && *req.TotalTickets <= 0 {
		return errors.New("total_tickets must be greater than zero")
	}
	if req.TicketPrice != nil && *req.TicketPrice < 0 {
		return errors.New("ticket_price must not be negative")
	}
	return nil
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if dec.Decode(&struct{}{}) == nil {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func (a *API) createEvent(w http.ResponseWriter, r *http.Request) {
	var req eventRequest
	if err := decodeJSON(w, r, &req); err != nil {
		badRequest(w, err)
		return
	}
	if err := validateEvent(req, true); err != nil {
		validationError(w, err)
		return
	}
	description := ""
	if req.Description != nil {
		description = *req.Description
	}
	e, err := a.svc.CreateEvent(r.Context(), service.CreateEventInput{
		Name: strings.TrimSpace(*req.Name), Description: description, DateTime: *req.DateTime,
		TotalTickets: *req.TotalTickets, TicketPrice: *req.TicketPrice,
	})
	if err != nil {
		a.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, e)
}

func parseID(r *http.Request, param string) (uuid.UUID, error) {
	return uuid.Parse(chi.URLParam(r, param))
}

func (a *API) getEvent(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "eventID")
	if err != nil {
		badRequest(w, errors.New("invalid event id"))
		return
	}
	e, err := a.svc.GetEvent(r.Context(), id)
	if err != nil {
		a.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (a *API) updateEvent(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "eventID")
	if err != nil {
		badRequest(w, errors.New("invalid event id"))
		return
	}
	var req eventRequest
	if err = decodeJSON(w, r, &req); err != nil {
		badRequest(w, err)
		return
	}
	if req.Name == nil && req.Description == nil && req.DateTime == nil && req.TotalTickets == nil && req.TicketPrice == nil {
		validationError(w, errors.New("at least one field is required"))
		return
	}
	if err = validateEvent(req, false); err != nil {
		validationError(w, err)
		return
	}
	if req.Name != nil {
		trimmed := strings.TrimSpace(*req.Name)
		req.Name = &trimmed
	}
	e, err := a.svc.UpdateEvent(r.Context(), id, service.UpdateEventInput(req))
	if err != nil {
		a.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (a *API) deleteEvent(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "eventID")
	if err != nil {
		badRequest(w, errors.New("invalid event id"))
		return
	}
	if err = a.svc.DeleteEvent(r.Context(), id); err != nil {
		a.handleError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *API) mockUser(r *http.Request) (uuid.UUID, error) {
	value := r.Header.Get("X-User-ID")
	if value == "" {
		return uuid.Nil, errors.New("X-User-ID header is required")
	}
	id, err := uuid.Parse(value)
	if err != nil {
		return uuid.Nil, errors.New("X-User-ID must be a valid UUID")
	}
	ok, err := a.svc.UserExists(r.Context(), id)
	if err != nil {
		return uuid.Nil, err
	}
	if !ok {
		return uuid.Nil, domain.ErrNotFound
	}
	return id, nil
}

func (a *API) createBooking(w http.ResponseWriter, r *http.Request) {
	eventID, err := parseID(r, "eventID")
	if err != nil {
		badRequest(w, errors.New("invalid event id"))
		return
	}
	userID, err := a.mockUser(r)
	if err != nil {
		a.handleError(w, err)
		return
	}
	var req struct {
		Quantity int `json:"quantity"`
	}
	if err = decodeJSON(w, r, &req); err != nil {
		badRequest(w, err)
		return
	}
	if req.Quantity <= 0 {
		validationError(w, errors.New("quantity must be greater than zero"))
		return
	}
	b, err := a.svc.CreateBooking(r.Context(), eventID, userID, req.Quantity)
	if err != nil {
		a.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, b)
}

func (a *API) getBooking(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "bookingID")
	if err != nil {
		badRequest(w, errors.New("invalid booking id"))
		return
	}
	b, err := a.svc.GetBooking(r.Context(), id)
	if err != nil {
		a.handleError(w, err)
		return
	}
	if !a.authorizeBooking(w, r, b) {
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *API) cancelBooking(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "bookingID")
	if err != nil {
		badRequest(w, errors.New("invalid booking id"))
		return
	}
	existing, err := a.svc.GetBooking(r.Context(), id)
	if err != nil {
		a.handleError(w, err)
		return
	}
	if !a.authorizeBooking(w, r, existing) {
		return
	}
	b, err := a.svc.CancelBooking(r.Context(), id)
	if err != nil {
		a.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *API) completePayment(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "bookingID")
	if err != nil {
		badRequest(w, errors.New("invalid booking id"))
		return
	}
	existing, err := a.svc.GetBooking(r.Context(), id)
	if err != nil {
		a.handleError(w, err)
		return
	}
	if !a.authorizeBooking(w, r, existing) {
		return
	}
	b, err := a.svc.CompletePayment(r.Context(), id)
	if err != nil {
		a.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

func (a *API) statistics(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r, "eventID")
	if err != nil {
		badRequest(w, errors.New("invalid event id"))
		return
	}
	stat, err := a.svc.Statistics(r.Context(), id)
	if err != nil {
		a.handleError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, stat)
}

func (a *API) authorizeBooking(w http.ResponseWriter, r *http.Request, b domain.Booking) bool {
	userID, err := a.mockUser(r)
	if err != nil {
		a.handleError(w, err)
		return false
	}
	if b.UserID != userID {
		writeError(w, http.StatusNotFound, "not_found", domain.ErrNotFound.Error())
		return false
	}
	return true
}

func (a *API) handleError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrInsufficientTickets), errors.Is(err, domain.ErrInvalidCapacity),
		errors.Is(err, domain.ErrEventHasBookings), errors.Is(err, domain.ErrBookingNotPending),
		errors.Is(err, domain.ErrBookingExpired), errors.Is(err, domain.ErrConfirmedCancellation):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	default:
		a.log.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal_error", "internal server error")
	}
}

func badRequest(w http.ResponseWriter, err error) {
	writeError(w, http.StatusBadRequest, "bad_request", err.Error())
}
func validationError(w http.ResponseWriter, err error) {
	writeError(w, http.StatusUnprocessableEntity, "validation_error", err.Error())
}
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
