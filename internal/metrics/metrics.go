package metrics

import (
	"bufio"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Snapshot contains the vLLM signals used by the autoscaler.
type Snapshot struct {
	CacheUsage      float64
	WaitingRequests float64
	TTFTP95Seconds  float64
}

type histogramBucket struct {
	le    float64
	count float64
}

// ParseSnapshot extracts the first matching metric values from Prometheus text.
// Metric names are configurable because vLLM has changed naming conventions across releases.
func ParseSnapshot(text, cacheMetric, queueMetric, ttftMetric string) (Snapshot, error) {
	values := map[string]float64{}
	ttftBuckets := make([]histogramBucket, 0)
	scanner := bufio.NewScanner(strings.NewReader(text))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, labels, ok := parseSample(line)
		if ok {
			if name == ttftMetric+"_bucket" {
				if upperBound, parseErr := strconv.ParseFloat(labels["le"], 64); parseErr == nil {
					ttftBuckets = append(ttftBuckets, histogramBucket{le: upperBound, count: value})
				}
			}
			if _, exists := values[name]; !exists {
				values[name] = value
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return Snapshot{}, err
	}

	missing := make([]string, 0, 3)
	for _, name := range []string{cacheMetric, queueMetric} {
		if _, ok := values[name]; !ok {
			missing = append(missing, name)
		}
	}
	ttft, ok := values[ttftMetric]
	if !ok {
		var quantileErr error
		ttft, quantileErr = histogramQuantile(ttftBuckets, 0.95)
		if quantileErr != nil {
			missing = append(missing, ttftMetric)
		}
	}
	if len(missing) > 0 {
		return Snapshot{}, fmt.Errorf("missing metrics: %s", strings.Join(missing, ", "))
	}
	return Snapshot{CacheUsage: values[cacheMetric], WaitingRequests: values[queueMetric], TTFTP95Seconds: ttft}, nil
}

func parseSample(line string) (string, float64, map[string]string, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return "", 0, nil, false
	}
	nameWithLabels := fields[0]
	name := nameWithLabels
	labels := map[string]string{}
	if brace := strings.IndexByte(name, '{'); brace >= 0 {
		name = name[:brace]
		labelText := strings.TrimSuffix(nameWithLabels[brace+1:], "}")
		for _, pair := range strings.Split(labelText, ",") {
			parts := strings.SplitN(pair, "=", 2)
			if len(parts) == 2 {
				labels[parts[0]] = strings.Trim(parts[1], "\"")
			}
		}
	}
	value, err := strconv.ParseFloat(fields[1], 64)
	return name, value, labels, err == nil && !math.IsNaN(value)
}

func histogramQuantile(buckets []histogramBucket, quantile float64) (float64, error) {
	if len(buckets) == 0 {
		return 0, fmt.Errorf("histogram has no buckets")
	}
	for index := 1; index < len(buckets); index++ {
		for previous := index; previous > 0 && buckets[previous].le < buckets[previous-1].le; previous-- {
			buckets[previous], buckets[previous-1] = buckets[previous-1], buckets[previous]
		}
	}
	total := buckets[len(buckets)-1].count
	if total <= 0 {
		return 0, fmt.Errorf("histogram has no observations")
	}
	target := total * quantile
	previousCount := 0.0
	previousUpper := 0.0
	for _, bucket := range buckets {
		if bucket.count >= target {
			if math.IsInf(bucket.le, 1) {
				return previousUpper, nil
			}
			if bucket.count == previousCount {
				return bucket.le, nil
			}
			fraction := (target - previousCount) / (bucket.count - previousCount)
			return previousUpper + fraction*(bucket.le-previousUpper), nil
		}
		previousCount = bucket.count
		previousUpper = bucket.le
	}
	return previousUpper, nil
}

// NormalizeQueue maps waiting requests to [0, 1] using the configured capacity.
func NormalizeQueue(waiting, capacity float64) float64 {
	if capacity <= 0 {
		return 0
	}
	return clamp(waiting/capacity, 0, 1)
}

// Pressure combines cache saturation and queue pressure into a bounded signal.
func Pressure(cacheUsage, waiting, queueCapacity float64) float64 {
	return clamp(clamp(cacheUsage, 0, 1)*0.6+NormalizeQueue(waiting, queueCapacity)*0.4, 0, 1)
}

// EMA tracks an exponentially weighted moving average.
type EMA struct {
	value float64
	alpha float64
	ready bool
}

func NewEMA(alpha float64) (*EMA, error) {
	if alpha <= 0 || alpha > 1 {
		return nil, fmt.Errorf("alpha must be > 0 and <= 1")
	}
	return &EMA{alpha: alpha}, nil
}

func (e *EMA) Update(sample float64) float64 {
	if !e.ready {
		e.value, e.ready = sample, true
		return e.value
	}
	e.value = e.alpha*sample + (1-e.alpha)*e.value
	return e.value
}

func (e *EMA) Value() (float64, bool) { return e.value, e.ready }

func clamp(value, lower, upper float64) float64 {
	return math.Min(math.Max(value, lower), upper)
}
