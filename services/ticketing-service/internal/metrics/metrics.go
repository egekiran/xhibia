package metrics

import (
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

const (
	TicketTypeFree = "free"
	TicketTypePaid = "paid"

	CheckinResultSuccess   = "success"
	CheckinResultDuplicate = "duplicate"
	CheckinResultInvalid   = "invalid"
)

type Metrics struct {
	registry            *prometheus.Registry
	httpRequestsTotal   *prometheus.CounterVec
	httpRequestDuration *prometheus.HistogramVec
	ticketsIssuedTotal  *prometheus.CounterVec
	checkinScansTotal   *prometheus.CounterVec
}

func New() *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	httpRequestsTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "xhibia_http_requests_total",
			Help: "Total number of HTTP requests handled by ticketing-service.",
		},
		[]string{"method", "route", "status"},
	)

	httpRequestDuration := prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "xhibia_http_request_duration_seconds",
			Help:    "HTTP request latency distribution in seconds for ticketing-service.",
			Buckets: prometheus.DefBuckets,
		},
		[]string{"method", "route"},
	)

	ticketsIssuedTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "xhibia_tickets_issued_total",
			Help: "Total number of tickets issued, partitioned by free or paid.",
		},
		[]string{"type"},
	)

	checkinScansTotal := prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "xhibia_checkin_scans_total",
			Help: "Total number of kiosk QR check-in scans partitioned by outcome.",
		},
		[]string{"result"},
	)

	reg.MustRegister(
		httpRequestsTotal,
		httpRequestDuration,
		ticketsIssuedTotal,
		checkinScansTotal,
	)

	// Pre-initialize known low-cardinality label series so dashboards show 0 baselines on startup.
	ticketsIssuedTotal.WithLabelValues(TicketTypeFree)
	ticketsIssuedTotal.WithLabelValues(TicketTypePaid)
	checkinScansTotal.WithLabelValues(CheckinResultSuccess)
	checkinScansTotal.WithLabelValues(CheckinResultDuplicate)
	checkinScansTotal.WithLabelValues(CheckinResultInvalid)

	return &Metrics{
		registry:            reg,
		httpRequestsTotal:   httpRequestsTotal,
		httpRequestDuration: httpRequestDuration,
		ticketsIssuedTotal:  ticketsIssuedTotal,
		checkinScansTotal:   checkinScansTotal,
	}
}

func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

func (m *Metrics) Middleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/metrics" {
				next.ServeHTTP(w, r)
				return
			}

			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)

			status := ww.Status()
			if status == 0 {
				status = http.StatusOK
			}

			route := "unmatched"
			if rctx := chi.RouteContext(r.Context()); rctx != nil {
				if pattern := rctx.RoutePattern(); pattern != "" {
					route = pattern
				}
			}

			m.httpRequestsTotal.WithLabelValues(r.Method, route, strconv.Itoa(status)).Inc()
			m.httpRequestDuration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
		})
	}
}

func (m *Metrics) RecordTicketIssued(ticketType string) {
	m.ticketsIssuedTotal.WithLabelValues(ticketType).Inc()
}

func (m *Metrics) RecordCheckinScan(result string) {
	m.checkinScansTotal.WithLabelValues(result).Inc()
}
