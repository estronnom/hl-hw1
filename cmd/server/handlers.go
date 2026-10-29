package main

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
)

type handlerInfo struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}

func handlersHandler(router *mux.Router) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		handlers := make([]handlerInfo, 0)
		err := router.Walk(func(route *mux.Route, _ *mux.Router, _ []*mux.Route) error {
			path, err := route.GetPathTemplate()
			if err != nil {
				return nil
			}
			if _, excluded := metricsBlacklist[path]; excluded {
				return nil
			}
			methods, err := route.GetMethods()
			if err != nil {
				return err
			}
			for _, method := range methods {
				handlers = append(handlers, handlerInfo{Method: method, Path: path})
			}
			return nil
		})
		if err != nil {
			http.Error(w, "cannot enumerate handlers", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(handlers)
	}
}
