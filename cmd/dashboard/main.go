package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
)

type handler struct {
	Method string `json:"method"`
	Path   string `json:"path"`
}
type object = map[string]any

var datasource = object{"type": "prometheus", "uid": "prometheus"}

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	user, password := os.Getenv("GRAFANA_ADMIN_USER"), os.Getenv("GRAFANA_ADMIN_PASSWORD")
	if user == "" || password == "" {
		return fmt.Errorf("GRAFANA_ADMIN_USER and GRAFANA_ADMIN_PASSWORD are required")
	}
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get("http://app-1:9090/handlers")
	if err != nil {
		return fmt.Errorf("get handlers: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("get handlers: HTTP %s", resp.Status)
	}
	var handlers []handler
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&handlers); err != nil {
		return fmt.Errorf("decode handlers: %w", err)
	}
	if len(handlers) == 0 {
		return fmt.Errorf("no handlers returned")
	}
	for _, h := range handlers {
		if h.Method == "" || h.Path == "" {
			return fmt.Errorf("invalid handler: %+v", h)
		}
	}
	data, err := json.Marshal(object{"dashboard": dashboard(handlers), "overwrite": true, "message": "Generated from application handlers"})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "http://grafana:3000/api/dashboards/db", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.SetBasicAuth(user, password)
	req.Header.Set("Content-Type", "application/json")
	result, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("save dashboard: %w", err)
	}
	defer result.Body.Close()
	if result.StatusCode < 200 || result.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(result.Body, 4096))
		return fmt.Errorf("save dashboard: HTTP %s: %s", result.Status, body)
	}
	log.Print("dashboard created or updated")
	return nil
}

func dashboard(handlers []handler) object {
	panels := []object{}
	id := 1
	for i, h := range handlers {
		y := i * 9
		panels = append(panels, object{"id": id, "type": "row", "title": h.Method + " " + h.Path, "collapsed": false, "gridPos": object{"x": 0, "y": y, "w": 24, "h": 1}})
		id++
		labels := "path=" + strconv.Quote(h.Path) + ",method=" + strconv.Quote(h.Method) + `,datacenter=~"${datacenter:regex}",pod_id=~"${pod_id:regex}"`
		bucket := "sum by (le) (rate(http_request_duration_seconds_bucket{" + labels + "}[$__rate_interval]))"
		targets := []object{}
		for j, q := range []string{"0.50", "0.95", "0.99"} {
			targets = append(targets, target(string(rune('A'+j)), "histogram_quantile("+q+", "+bucket+")", "p"+q[2:]))
		}
		panels = append(panels, panel(id, "Latency", "s", 0, y+1, targets))
		id++
		panels = append(panels, panel(id, "RPS", "reqps", 8, y+1, []object{target("A", "sum(rate(http_requests_total{"+labels+"}[$__rate_interval]))", "RPS")}))
		id++
		panels = append(panels, panel(id, "Errors by status", "reqps", 16, y+1, []object{target("A", "sum by (status) (rate(http_requests_total{"+labels+`,status=~"4..|5.."}[$__rate_interval]))`, "{{status}}")}))
		id++
	}
	variable := func(name, query string) object {
		return object{"name": name, "type": "query", "datasource": datasource, "query": object{"query": query, "refId": "PrometheusVariableQueryEditor-VariableQuery"}, "definition": query, "refresh": 1, "multi": true, "includeAll": true, "current": object{"text": "All", "value": "$__all"}}
	}
	return object{"uid": "items-service", "title": "Items service", "editable": false, "schemaVersion": 39, "timezone": "browser", "refresh": "10s", "time": object{"from": "now-15m", "to": "now"}, "templating": object{"list": []object{variable("datacenter", `label_values(http_requests_total, datacenter)`), variable("pod_id", `label_values(http_requests_total{datacenter=~"${datacenter:regex}"}, pod_id)`)}}, "panels": panels}
}
func target(ref, expr, legend string) object {
	return object{"refId": ref, "expr": expr, "legendFormat": legend, "datasource": datasource}
}
func panel(id int, title, unit string, x, y int, targets []object) object {
	return object{"id": id, "type": "timeseries", "title": title, "datasource": datasource, "gridPos": object{"x": x, "y": y, "w": 8, "h": 8}, "targets": targets, "fieldConfig": object{"defaults": object{"unit": unit}, "overrides": []object{}}, "options": object{"legend": object{"displayMode": "list", "placement": "bottom"}}}
}
