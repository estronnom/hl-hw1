package main

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"sync"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type item struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type store struct {
	mu     sync.RWMutex
	nextID int64
	items  map[int64]item
}

func newRouter() *mux.Router {
	s := &store{items: make(map[int64]item)}
	r := mux.NewRouter()
	r.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }).Methods(http.MethodGet)
	r.HandleFunc("/items", s.create).Methods(http.MethodPost)
	r.HandleFunc("/items/{id}", s.get).Methods(http.MethodGet)
	r.HandleFunc("/items/{id}", s.update).Methods(http.MethodPut)
	return r
}

func readName(w http.ResponseWriter, r *http.Request) (string, bool) {
	var input struct {
		Name string `json:"name"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return "", false
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		http.Error(w, "invalid JSON body", http.StatusBadRequest)
		return "", false
	}
	if input.Name == "" {
		http.Error(w, "name is required", http.StatusBadRequest)
		return "", false
	}
	return input.Name, true
}

func writeItem(w http.ResponseWriter, status int, value item) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (s *store) create(w http.ResponseWriter, r *http.Request) {
	name, ok := readName(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	s.nextID++
	value := item{ID: s.nextID, Name: name}
	s.items[value.ID] = value
	s.mu.Unlock()
	w.Header().Set("Location", "/items/"+strconv.FormatInt(value.ID, 10))
	writeItem(w, http.StatusCreated, value)
}

func itemID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(mux.Vars(r)["id"], 10, 64)
	return id, err == nil && id > 0
}

func (s *store) get(w http.ResponseWriter, r *http.Request) {
	id, valid := itemID(r)
	if !valid {
		http.NotFound(w, r)
		return
	}
	s.mu.RLock()
	value, ok := s.items[id]
	s.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeItem(w, http.StatusOK, value)
}

func (s *store) update(w http.ResponseWriter, r *http.Request) {
	id, valid := itemID(r)
	if !valid {
		http.NotFound(w, r)
		return
	}
	name, valid := readName(w, r)
	if !valid {
		return
	}
	s.mu.Lock()
	value, ok := s.items[id]
	if ok {
		value.Name = name
		s.items[id] = value
	}
	s.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeItem(w, http.StatusOK, value)
}

func main() {
	podID, datacenter := os.Getenv("POD_ID"), os.Getenv("DATACENTER")
	if podID == "" || datacenter == "" {
		log.Fatal("POD_ID and DATACENTER must be set")
	}
	registry := prometheus.NewRegistry()
	metrics := newMetrics(registry, podID, datacenter)
	router := newRouter()

	probability := 0.0
	if raw := os.Getenv("ERROR_PROBABILITY"); raw != "" {
		var err error
		probability, err = strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(probability) || probability < 0 || probability > 1 {
			log.Fatal("ERROR_PROBABILITY must be a number between 0 and 1")
		}
	}
	if probability > 0 {
		router.Use(injectErrors(probability))
	}

	metricsMux := http.NewServeMux()
	metricsMux.Handle("GET /metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}))
	metricsMux.HandleFunc("GET /handlers", handlersHandler(router))
	metricsServer := &http.Server{Addr: ":9090", Handler: metricsMux}
	go func() { log.Fatal(metricsServer.ListenAndServe()) }()

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", metrics.middleware(router)))
}
