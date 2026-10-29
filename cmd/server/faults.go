package main

import (
	"math/rand"
	"net/http"
)

func injectErrors(probability float64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, excluded := metricsBlacklist[r.URL.Path]; !excluded && rand.Float64() < probability {
				status := http.StatusBadRequest
				if rand.Intn(2) == 0 {
					status = http.StatusInternalServerError
				}
				http.Error(w, "injected error", status)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
