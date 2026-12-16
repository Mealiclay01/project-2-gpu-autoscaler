package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mealiclay01/project-2-gpu-autoscaler/internal/metrics"
)

type config struct {
	listen        string
	target        string
	cacheMetric   string
	queueMetric   string
	ttftMetric    string
	queueCapacity float64
	alpha         float64
	interval      time.Duration
}

type state struct {
	mu           sync.RWMutex
	latest       metrics.Snapshot
	pressure     float64
	queueRatio   float64
	ttftEMA      float64
	scrapeOK     float64
	scrapeErrors uint64
	lastScrape   time.Time
}

func main() {
	cfg := loadConfig()
	current := &state{}
	client := &http.Client{Timeout: 3 * time.Second}

	refresh := func() {
		request, err := http.NewRequest(http.MethodGet, cfg.target, nil)
		if err == nil {
			response, requestErr := client.Do(request)
			if requestErr == nil {
				body, readErr := io.ReadAll(io.LimitReader(response.Body, 2<<20))
				response.Body.Close()
				if response.StatusCode == http.StatusOK && readErr == nil {
					if snapshot, parseErr := metrics.ParseSnapshot(string(body), cfg.cacheMetric, cfg.queueMetric, cfg.ttftMetric); parseErr == nil {
						current.update(snapshot, cfg)
						return
					}
				}
			}
		}
		current.mu.Lock()
		current.scrapeOK = 0
		current.scrapeErrors++
		current.lastScrape = time.Now()
		current.mu.Unlock()
	}

	go func() {
		refresh()
		ticker := time.NewTicker(cfg.interval)
		defer ticker.Stop()
		for range ticker.C {
			refresh()
		}
	}()

	http.HandleFunc("/healthz", func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusOK) })
	http.HandleFunc("/metrics", func(writer http.ResponseWriter, _ *http.Request) { current.writeMetrics(writer) })
	log.Printf("exporter listening on %s, scraping %s", cfg.listen, cfg.target)
	log.Fatal(http.ListenAndServe(cfg.listen, nil))
}

func (s *state) update(snapshot metrics.Snapshot, cfg config) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latest = snapshot
	s.pressure = metrics.Pressure(snapshot.CacheUsage, snapshot.WaitingRequests, cfg.queueCapacity)
	s.queueRatio = metrics.NormalizeQueue(snapshot.WaitingRequests, cfg.queueCapacity)
	if s.ttftEMA == 0 {
		s.ttftEMA = snapshot.TTFTP95Seconds
	} else {
		s.ttftEMA = cfg.alpha*snapshot.TTFTP95Seconds + (1-cfg.alpha)*s.ttftEMA
	}
	s.scrapeOK = 1
	s.lastScrape = time.Now()
}

func (s *state) writeMetrics(writer http.ResponseWriter) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	fmt.Fprintf(writer, "# TYPE llm_kv_cache_pressure_index gauge\nllm_kv_cache_pressure_index %g\n", s.pressure)
	fmt.Fprintf(writer, "# TYPE llm_queue_pressure_ratio gauge\nllm_queue_pressure_ratio %g\n", s.queueRatio)
	fmt.Fprintf(writer, "# TYPE llm_ttft_p95_ema_seconds gauge\nllm_ttft_p95_ema_seconds %g\n", s.ttftEMA)
	fmt.Fprintf(writer, "# TYPE llm_vllm_gpu_cache_usage_ratio gauge\nllm_vllm_gpu_cache_usage_ratio %g\n", s.latest.CacheUsage)
	fmt.Fprintf(writer, "# TYPE llm_vllm_requests_waiting gauge\nllm_vllm_requests_waiting %g\n", s.latest.WaitingRequests)
	fmt.Fprintf(writer, "# TYPE llm_exporter_scrape_success gauge\nllm_exporter_scrape_success %g\n", s.scrapeOK)
	fmt.Fprintf(writer, "# TYPE llm_exporter_scrape_errors_total counter\nllm_exporter_scrape_errors_total %d\n", s.scrapeErrors)
}

func loadConfig() config {
	return config{
		listen:        env("LISTEN_ADDR", ":8080"),
		target:        env("VLLM_METRICS_URL", "http://127.0.0.1:8000/metrics"),
		cacheMetric:   env("CACHE_METRIC", "vllm:gpu_cache_usage_perc"),
		queueMetric:   env("QUEUE_METRIC", "vllm:num_requests_waiting"),
		ttftMetric:    env("TTFT_METRIC", "vllm:time_to_first_token_seconds"),
		queueCapacity: envFloat("QUEUE_CAPACITY", 10),
		alpha:         envFloat("EMA_ALPHA", 0.3),
		interval:      time.Duration(envFloat("SCRAPE_INTERVAL_SECONDS", 5) * float64(time.Second)),
	}
}

func env(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envFloat(name string, fallback float64) float64 {
	value, err := strconv.ParseFloat(os.Getenv(name), 64)
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}
