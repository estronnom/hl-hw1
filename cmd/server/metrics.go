package main

import (
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
)

var metricsBlacklist = map[string]struct{}{
	"/health":   {},
	"/metrics":  {},
	"/handlers": {},
}

type metrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func newMetrics(reg prometheus.Registerer, podID, datacenter string) *metrics {
	labels := prometheus.Labels{"pod_id": podID, "datacenter": datacenter}
	m := &metrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total", Help: "Total HTTP requests.", ConstLabels: labels,
		}, []string{"path", "method", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "http_request_duration_seconds", Help: "HTTP request duration in seconds.", ConstLabels: labels,
			Buckets: []float64{0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5},
		}, []string{"path", "method"}),
	}
	reg.MustRegister(m.requests, m.duration)
	return m
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status != 0 {
		return
	}
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (m *metrics) middleware(router *mux.Router) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, excluded := metricsBlacklist[r.URL.Path]; excluded {
			router.ServeHTTP(w, r)
			return
		}
		path := "unmatched"
		var match mux.RouteMatch
		if router.Match(r, &match) && match.Route != nil {
			if template, err := match.Route.GetPathTemplate(); err == nil {
				path = template
			}
		}
		method := r.Method
		switch method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch, http.MethodHead, http.MethodOptions, http.MethodConnect, http.MethodTrace:
		default:
			method = "OTHER"
		}
		started := time.Now()
		wrapped := &statusWriter{ResponseWriter: w}
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("HTTP handler panic: %v", recovered)
				if wrapped.status == 0 {
					http.Error(wrapped, "internal server error", http.StatusInternalServerError)
				}
			}
			if wrapped.status == 0 {
				wrapped.status = http.StatusOK
			}
			m.requests.WithLabelValues(path, method, strconv.Itoa(wrapped.status)).Inc()
			m.duration.WithLabelValues(path, method).Observe(time.Since(started).Seconds())
		}()
		router.ServeHTTP(wrapped, r)
	})
}
