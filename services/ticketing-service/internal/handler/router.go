package handler

import (
	"net/http"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/auth"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/metrics"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func NewRouter(h *Handler, verifier *auth.Verifier, m *metrics.Metrics) http.Handler {
	if m == nil {
		m = metrics.New()
	}

	r := chi.NewRouter()

	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(15 * time.Second))
	r.Use(m.Middleware())

	r.Get("/health", h.Health)
	r.Handle("/metrics", m.Handler())

	r.Route("/api/v1", func(r chi.Router) {
		// Public ticket type catalog & event capacity summary.
		r.Get("/tickets/types", h.ListTicketTypes)
		r.Get("/tickets/events/{event_id}/capacity", h.GetEventCapacity)

		// JWT-authenticated routes.
		r.Group(func(r chi.Router) {
			r.Use(auth.Authenticate(verifier))

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Post("/tickets/types", h.CreateTicketType)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Put("/tickets/events/{event_id}/capacity", h.SetEventCapacity)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Post("/tickets/events/{event_id}/promo-codes", h.CreatePromoCode)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Get("/tickets/events/{event_id}/promo-codes", h.ListPromoCodes)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Patch("/tickets/promo-codes/{promo_code_id}", h.UpdatePromoCode)

			r.Post("/tickets/promo-codes/validate", h.ValidatePromoCode)

			r.Post("/tickets/purchase", h.PurchaseTicket)
			r.Post("/tickets/{ticket_id}/finalize", h.FinalizeTicket)
			r.Post("/tickets/{ticket_id}/cancel", h.CancelTicket)
			r.Get("/tickets/my", h.ListMyTickets)

			// Ticket Waitlist
			r.Post("/tickets/types/{ticket_type_id}/waitlist", h.JoinWaitlist)
			r.Delete("/tickets/types/{ticket_type_id}/waitlist", h.LeaveWaitlist)
			r.Get("/tickets/waitlist/my", h.ListMyWaitlist)
			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Get("/tickets/events/{event_id}/waitlist", h.ListEventWaitlist)

			// Organizer Reports & CSV Export
			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Get("/tickets/events/{event_id}/summary", h.GetEventSummary)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Get("/tickets/events/{event_id}/attendees/export", h.ExportEventAttendeesCSV)

			// Outbound Webhooks
			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Post("/tickets/events/{event_id}/webhooks", h.CreateWebhookEndpoint)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Get("/tickets/events/{event_id}/webhooks", h.ListWebhookEndpoints)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Patch("/tickets/webhooks/{webhook_id}", h.UpdateWebhookEndpoint)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Delete("/tickets/webhooks/{webhook_id}", h.DeleteWebhookEndpoint)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Get("/tickets/webhooks/{webhook_id}/deliveries", h.ListWebhookDeliveries)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Post("/tickets/webhooks/{webhook_id}/test", h.SendTestWebhook)

			r.With(auth.RequireRoles(domain.RoleKiosk, domain.RoleOrganizer, domain.RoleSuperAdmin)).
				Post("/checkin/scan", h.ScanCheckIn)

			r.With(auth.RequireRoles(domain.RoleKiosk, domain.RoleOrganizer, domain.RoleSuperAdmin)).
				Get("/checkin/events/{event_id}/snapshot", h.GetCheckinSnapshot)

			r.With(auth.RequireRoles(domain.RoleKiosk, domain.RoleOrganizer, domain.RoleSuperAdmin)).
				Post("/checkin/events/{event_id}/sync", h.SyncOfflineCheckIns)

			// Box Office / On-Site Desk API
			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer, domain.RoleKiosk)).
				Get("/desk/events/{event_id}/attendees", h.ListDeskAttendees)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer, domain.RoleKiosk)).
				Patch("/desk/tickets/{ticket_id}/attendee", h.UpdateDeskAttendee)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer, domain.RoleKiosk)).
				Post("/desk/tickets/{ticket_id}/badge", h.PrintDeskBadge)

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer, domain.RoleKiosk)).
				Post("/desk/walk-in", h.CreateWalkInTicket)
		})
	})

	return r
}
