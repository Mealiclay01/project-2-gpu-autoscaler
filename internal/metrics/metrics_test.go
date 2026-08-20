package metrics

import "testing"

func TestParseSnapshot(t *testing.T) {
	text := `# HELP vllm:gpu_cache_usage_perc cache
vllm:gpu_cache_usage_perc{pod="vllm-0"} 0.85
vllm:num_requests_waiting 5
vllm:time_to_first_token_seconds 0.25
`
	got, err := ParseSnapshot(text, "vllm:gpu_cache_usage_perc", "vllm:num_requests_waiting", "vllm:time_to_first_token_seconds")
	if err != nil {
		t.Fatal(err)
	}
	if got.CacheUsage != 0.85 || got.WaitingRequests != 5 || got.TTFTP95Seconds != 0.25 {
		t.Fatalf("unexpected snapshot: %#v", got)
	}
}

func TestParseSnapshotUsesTTFTHistogram(t *testing.T) {
	text := `vllm:gpu_cache_usage_perc 0.4
vllm:num_requests_waiting 2
vllm:time_to_first_token_seconds_bucket{le="0.1"} 1
vllm:time_to_first_token_seconds_bucket{le="0.5"} 19
vllm:time_to_first_token_seconds_bucket{le="+Inf"} 20
`
	got, err := ParseSnapshot(text, "vllm:gpu_cache_usage_perc", "vllm:num_requests_waiting", "vllm:time_to_first_token_seconds")
	if err != nil {
		t.Fatal(err)
	}
	if got.TTFTP95Seconds != 0.5 {
		t.Fatalf("TTFT p95 = %v, want 0.5", got.TTFTP95Seconds)
	}
}

func TestPressureClampsAndWeightsSignals(t *testing.T) {
	if got := Pressure(0.85, 5, 10); got != 0.71 {
		t.Fatalf("pressure = %v, want 0.71", got)
	}
	if got := Pressure(2, 100, 10); got != 1 {
		t.Fatalf("pressure = %v, want 1", got)
	}
}

func TestEMA(t *testing.T) {
	ema, err := NewEMA(0.5)
	if err != nil {
		t.Fatal(err)
	}
	if got := ema.Update(1); got != 1 {
		t.Fatalf("first EMA = %v, want 1", got)
	}
	if got := ema.Update(0); got != 0.5 {
		t.Fatalf("second EMA = %v, want 0.5", got)
	}
}
