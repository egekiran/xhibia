package handler

import (
	"net/http"
	"time"

	"github.com/egekiran/xhibia/services/ticketing-service/internal/auth"
	"github.com/egekiran/xhibia/services/ticketing-service/internal/domain"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func NewRouter(h *Handler, verifier *auth.Verifier) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(15 * time.Second))

	r.Get("/health", h.Health)

	r.Route("/api/v1", func(r chi.Router) {
		// Public ticket type catalog.
		r.Get("/tickets/types", h.ListTicketTypes)

		// JWT-authenticated routes.
		r.Group(func(r chi.Router) {
			r.Use(auth.Authenticate(verifier))

			r.With(auth.RequireRoles(domain.RoleSuperAdmin, domain.RoleOrganizer)).
				Post("/tickets/types", h.CreateTicketType)

			r.Post("/tickets/purchase", h.PurchaseTicket)
			r.Post("/tickets/{ticket_id}/finalize", h.FinalizeTicket)
			r.Get("/tickets/my", h.ListMyTickets)

			r.With(auth.RequireRoles(domain.RoleKiosk, domain.RoleOrganizer, domain.RoleSuperAdmin)).
				Post("/checkin/scan", h.ScanCheckIn)
		})
	})

	return r
}
