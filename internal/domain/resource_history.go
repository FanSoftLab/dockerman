// resource_history.go — bounded in-memory resource history plus
// the aggregation helpers used by the sparkline dashboards.

package domain

import (
	"fmt"
	"time"
)

// resourceHistoryCap bounds every ring buffer. At one sample per 3s tick this
// is ~15 minutes of history, which is exactly what the 1m/5m/15m aggregates
// need, and it guarantees the model cannot grow without limit.
const resourceHistoryCap = 300

// ResourceRing is a fixed-capacity FIFO of ResourceSample. The zero value is
// usable and defaults to resourceHistoryCap.
type ResourceRing struct {
	samples []ResourceSample
	cap     int
	head    int
	count   int
}

// NewResourceRing builds a ring with an explicit capacity (<=0 uses the
// default).
func NewResourceRing(capacity int) ResourceRing {
	if capacity <= 0 {
		capacity = resourceHistoryCap
	}
	return ResourceRing{cap: capacity}
}

// Cap returns the effective capacity.
func (r *ResourceRing) Cap() int {
	if r.cap <= 0 {
		return resourceHistoryCap
	}
	return r.cap
}

// Add appends a sample, overwriting the oldest one when the cap is reached.
// O(1) time complexity.
func (r *ResourceRing) Add(s ResourceSample) {
	cap := r.Cap()
	if cap <= 0 {
		return
	}
	if r.count < cap {
		// Buffer not full yet, just append
		r.samples = append(r.samples, s)
		r.count++
	} else {
		// Buffer full, overwrite oldest (head)
		r.samples[r.head] = s
		r.head = (r.head + 1) % cap
	}
}

// Samples returns the buffered samples, oldest first. The slice is a copy:
// it is rendered on every frame and must not alias the ring's internal
// storage, or a caller mutation would corrupt future samples.
func (r *ResourceRing) Samples() []ResourceSample {
	if r.count == 0 {
		return nil
	}
	out := make([]ResourceSample, r.count)
	if r.head+r.count <= len(r.samples) {
		copy(out, r.samples[r.head:r.head+r.count])
	} else {
		n := copy(out, r.samples[r.head:])
		copy(out[n:], r.samples[:r.count-n])
	}
	return out
}

// Len returns the number of buffered samples.
func (r *ResourceRing) Len() int { return r.count }

// Reset clears the buffer (used when the selected container changes).
func (r *ResourceRing) Reset() {
	r.samples = r.samples[:0]
	r.head = 0
	r.count = 0
}

// Last returns the newest sample.
func (r *ResourceRing) Last() (ResourceSample, bool) {
	if r.count == 0 {
		return ResourceSample{}, false
	}
	idx := (r.head + r.count - 1) % r.cap
	return r.samples[idx], true
}

// CacheKey returns a value that changes when the ring buffer content changes.
// Used for cache invalidation in AveragesForCached.
func (r *ResourceRing) CacheKey() uint64 {
	return uint64(r.count)<<32 | uint64(r.head)
}

// ResourceAverages is the aggregate of a time window of samples.
type ResourceAverages struct {
	Window  time.Duration
	Samples int
	CPU     float64
	Mem     float64
	// NetRate is the average combined rx+tx throughput in bytes/second over the
	// window, derived from the cumulative counters.
	NetRate float64
}

// Label renders the window as "1m" / "5m" / "15m".
func (a ResourceAverages) Label() string {
	if a.Window >= time.Hour {
		return fmt.Sprintf("%dh", int(a.Window.Hours()))
	}
	return fmt.Sprintf("%dm", int(a.Window.Minutes()))
}

// resourceWindows are the aggregation windows the dashboards show.
var resourceWindows = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}

// AverageOver averages the samples that fall inside [now-window, now]. When no
// sample is recent enough, the result reports zero samples so the caller can
// render "n/a" instead of a misleading 0%.
func AverageOver(samples []ResourceSample, window time.Duration, now time.Time) ResourceAverages {
	out := ResourceAverages{Window: window}
	if len(samples) == 0 || window <= 0 {
		return out
	}
	cutoff := now.Add(-window)
	var sumCPU, sumMem float64
	var first, last ResourceSample
	for _, s := range samples {
		if s.Time.Before(cutoff) {
			continue
		}
		if out.Samples == 0 {
			first = s
		}
		last = s
		out.Samples++
		sumCPU += s.CPU
		sumMem += s.Mem
	}
	if out.Samples == 0 {
		return out
	}
	out.CPU = sumCPU / float64(out.Samples)
	out.Mem = sumMem / float64(out.Samples)
	if elapsed := last.Time.Sub(first.Time).Seconds(); elapsed > 0 {
		rx := int64(last.NetRx) - int64(first.NetRx)
		tx := int64(last.NetTx) - int64(first.NetTx)
		if delta := rx + tx; delta > 0 {
			out.NetRate = float64(delta) / elapsed
		}
	}
	return out
}

// AveragesFor computes the 1m/5m/15m aggregates in one pass-per-window.
func AveragesFor(samples []ResourceSample, now time.Time) []ResourceAverages {
	out := make([]ResourceAverages, 0, len(resourceWindows))
	for _, w := range resourceWindows {
		out = append(out, AverageOver(samples, w, now))
	}
	return out
}

// AveragesCache holds cached aggregate computations.
type AveragesCache struct {
	key   uint64
	at    time.Time
	avgs  []ResourceAverages
}

// AveragesForCached computes the 1m/5m/15m aggregates with caching.
// The cache is invalidated when the samples slice changes (new sample added).
// cacheKey should be a value that changes when the underlying data changes
// (e.g., ring buffer count * capacity + head).
func AveragesForCached(samples []ResourceSample, now time.Time, cacheKey uint64, cache *AveragesCache) []ResourceAverages {
	if cache.key == cacheKey && cache.at.Equal(now) && len(cache.avgs) == len(resourceWindows) {
		return cache.avgs
	}
	out := make([]ResourceAverages, 0, len(resourceWindows))
	for _, w := range resourceWindows {
		out = append(out, AverageOver(samples, w, now))
	}
	cache.key = cacheKey
	cache.at = now
	cache.avgs = out
	return out
}

// netRateSeries converts the cumulative network counters into a per-interval
// byte/second series (one point fewer than the sample count).
func NetRateSeries(samples []ResourceSample) []float64 {
	if len(samples) < 2 {
		return nil
	}
	out := make([]float64, 0, len(samples)-1)
	for i := 1; i < len(samples); i++ {
		elapsed := samples[i].Time.Sub(samples[i-1].Time).Seconds()
		if elapsed <= 0 {
			out = append(out, 0)
			continue
		}
		rx := int64(samples[i].NetRx) - int64(samples[i-1].NetRx)
		tx := int64(samples[i].NetTx) - int64(samples[i-1].NetTx)
		delta := rx + tx
		if delta < 0 {
			// Counters reset (container restarted): treat it as idle rather than
			// rendering a negative spike.
			delta = 0
		}
		out = append(out, float64(delta)/elapsed)
	}
	return out
}

// normalizeSeries scales an arbitrary series onto 0..100 (relative to its own
// maximum) so it can be drawn by the percentage-based sparkline. The peak is
// returned so the caller can label the scale.
func NormalizeSeries(series []float64) ([]float64, float64) {
	var peak float64
	for _, v := range series {
		if v > peak {
			peak = v
		}
	}
	if peak <= 0 {
		return make([]float64, len(series)), 0
	}
	out := make([]float64, len(series))
	for i, v := range series {
		out[i] = v / peak * 100
	}
	return out, peak
}

// dockerCPUSeries / dockerMemSeries project the aggregate container load.
func DockerCPUSeries(samples []ResourceSample) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = s.DockerCPU
	}
	return out
}

// DockerMemSeries extracts the DockerMem field from each sample for the
// aggregate container memory sparkline.
func DockerMemSeries(samples []ResourceSample) []float64 {
	out := make([]float64, len(samples))
	for i, s := range samples {
		out[i] = s.DockerMem
	}
	return out
}

// containerSampleFrom builds a per-container sample from a realtime stats
// reading. Memory is stored as a percentage of the container's limit.
func ContainerSampleFrom(st ContainerRealtimeStats, now time.Time) ResourceSample {
	memPct := 0.0
	if st.MemoryLimit > 0 {
		memPct = float64(st.MemoryUsage) / float64(st.MemoryLimit) * 100
	}
	return ResourceSample{
		Time:  now,
		CPU:   st.CPUPercent,
		Mem:   memPct,
		NetRx: st.NetworkRx,
		NetTx: st.NetworkTx,
	}
}

// formatRate renders a bytes/second value for the dashboards.
func FormatRate(bytesPerSec float64) string {
	if bytesPerSec <= 0 {
		return "0 B/s"
	}
	return formatBytes(int64(bytesPerSec)) + "/s"
}
