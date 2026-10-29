package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var client = &http.Client{Timeout: 2 * time.Second}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	target := os.Getenv("TARGET_URL")
	if target == "" {
		target = "http://nginx:8080"
	}
	rawRate := os.Getenv("TARGET_RPS")
	if rawRate == "" {
		rawRate = "50"
	}
	rate, err := strconv.ParseFloat(rawRate, 64)
	if err != nil || math.IsNaN(rate) || math.IsInf(rate, 0) || rate <= 0 || rate > 10000 {
		return fmt.Errorf("TARGET_RPS must be greater than 0 and at most 10000")
	}
	rawRamp := os.Getenv("RAMP_DURATION")
	if rawRamp == "" {
		rawRamp = "2m"
	}
	ramp, err := time.ParseDuration(rawRamp)
	if err != nil || ramp <= 0 {
		return fmt.Errorf("RAMP_DURATION must be a positive duration")
	}
	seedURLs := os.Getenv("SEED_URLS")
	if seedURLs == "" {
		seedURLs = "http://app-1:8080,http://app-2:8080"
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	for _, url := range strings.Split(seedURLs, ",") {
		url = strings.TrimRight(strings.TrimSpace(url), "/")
		if url == "" {
			return fmt.Errorf("SEED_URLS must not contain empty addresses")
		}
		if err := seed(ctx, url); err != nil {
			return err
		}
	}
	log.Printf("load started: target %.2f RPS, ramp %s", rate, ramp)
	start := time.Now()
	rampSeconds := ramp.Seconds()
	rampRequests := rate * rampSeconds / 2
	limit := make(chan struct{}, 128)
	for n := 1; ; n++ {
		count := float64(n)
		var seconds float64
		if count <= rampRequests {
			seconds = math.Sqrt(2 * count * rampSeconds / rate)
		} else {
			seconds = rampSeconds + (count-rampRequests)/rate
		}
		delay := time.Until(start.Add(time.Duration(seconds * float64(time.Second))))
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return nil
			case <-timer.C:
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case limit <- struct{}{}:
			go func() { defer func() { <-limit }(); send(ctx, target) }()
		default:
			log.Print("request skipped: too many requests in flight")
		}
	}
}

func seed(ctx context.Context, base string) error {
	for {
		status, _, err := request(ctx, http.MethodGet, base+"/items/1", "")
		if err == nil && status == http.StatusOK {
			return nil
		}
		if err == nil && status == http.StatusNotFound {
			status, body, postErr := request(ctx, http.MethodPost, base+"/items", `{"name":"load seed"}`)
			if postErr == nil && status == http.StatusCreated {
				var item struct {
					ID int64 `json:"id"`
				}
				if json.Unmarshal(body, &item) == nil && item.ID == 1 {
					return nil
				}
				return fmt.Errorf("unexpected seed response from %s: %s", base, body)
			}
		}
		log.Printf("waiting for seed on %s (status %d, error %v)", base, status, err)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func send(ctx context.Context, base string) {
	method, path, body, expected := http.MethodGet, "/items/1", "", http.StatusOK
	choice := rand.Intn(100)
	if choice < 10 {
		method, path, body, expected = http.MethodPost, "/items", `{"name":"load"}`, http.StatusCreated
	} else if choice < 55 {
		method, body = http.MethodPut, `{"name":"load"}`
	}
	status, _, err := request(ctx, method, base+path, body)
	if ctx.Err() != nil {
		return
	}
	if err != nil {
		log.Printf("%s %s: %v", method, path, err)
		return
	}
	if status != expected && status != http.StatusBadRequest && status != http.StatusInternalServerError {
		log.Printf("%s %s: unexpected status %d", method, path, status)
	}
}

func request(ctx context.Context, method, url, body string) (int, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, data, err
}
