package domain

import (
	"testing"
	"time"
)

// Samples must return a defensive copy: mutating the returned slice (as a
// renderer might, e.g. normalizing in place) can never corrupt the ring.
func TestResourceRingSamplesIsDefensiveCopy(t *testing.T) {
	r := NewResourceRing(4)
	for i := range 3 { // pre-wrap path
		r.Add(ResourceSample{Time: time.Unix(int64(i), 0), CPU: float64(i)})
	}
	s := r.Samples()
	s[0].CPU = 999
	if got := r.Samples()[0].CPU; got != 0 {
		t.Fatalf("pre-wrap aliasing: ring CPU = %v, want 0", got)
	}

	for i := range 6 { // push past cap -> wrapped path
		r.Add(ResourceSample{Time: time.Unix(int64(10+i), 0), CPU: float64(i)})
	}
	s = r.Samples()
	s[1].CPU = 999
	after := r.Samples()
	if len(after) != 4 {
		t.Fatalf("len = %d, want cap 4", len(after))
	}
	if after[1].CPU == 999 {
		t.Fatal("wrapped aliasing: mutation leaked into the ring")
	}
	want := []float64{2, 3, 4, 5} // oldest first after wrap
	for i, w := range want {
		if after[i].CPU != w {
			t.Errorf("after[%d].CPU = %v, want %v", i, after[i].CPU, w)
		}
	}
}

func TestResourceRing_AddAndLen(t *testing.T) {
	r := NewResourceRing(3)
	if r.Len() != 0 {
		t.Errorf("empty ring Len() = %d, want 0", r.Len())
	}
	r.Add(ResourceSample{Time: time.Unix(1, 0), CPU: 10})
	if r.Len() != 1 {
		t.Errorf("after 1 add Len() = %d, want 1", r.Len())
	}
	r.Add(ResourceSample{Time: time.Unix(2, 0), CPU: 20})
	r.Add(ResourceSample{Time: time.Unix(3, 0), CPU: 30})
	if r.Len() != 3 {
		t.Errorf("after 3 adds Len() = %d, want 3", r.Len())
	}
	// Adding past capacity should not increase length
	r.Add(ResourceSample{Time: time.Unix(4, 0), CPU: 40})
	if r.Len() != 3 {
		t.Errorf("after 4 adds (cap 3) Len() = %d, want 3", r.Len())
	}
}

func TestResourceRing_Cap(t *testing.T) {
	r := NewResourceRing(10)
	if r.Cap() != 10 {
		t.Errorf("Cap() = %d, want 10", r.Cap())
	}
	// Zero capacity should use default
	r2 := NewResourceRing(0)
	if r2.Cap() != resourceHistoryCap {
		t.Errorf("Cap() with 0 = %d, want %d", r2.Cap(), resourceHistoryCap)
	}
	// Negative capacity should use default
	r3 := NewResourceRing(-5)
	if r3.Cap() != resourceHistoryCap {
		t.Errorf("Cap() with -5 = %d, want %d", r3.Cap(), resourceHistoryCap)
	}
}

func TestResourceRing_SamplesEmpty(t *testing.T) {
	r := NewResourceRing(5)
	samples := r.Samples()
	if samples != nil {
		t.Errorf("empty ring Samples() = %v, want nil", samples)
	}
}

func TestResourceRing_SamplesOrder(t *testing.T) {
	r := NewResourceRing(5)
	now := time.Now()
	r.Add(ResourceSample{Time: now.Add(-3 * time.Second), CPU: 10})
	r.Add(ResourceSample{Time: now.Add(-2 * time.Second), CPU: 20})
	r.Add(ResourceSample{Time: now.Add(-1 * time.Second), CPU: 30})
	samples := r.Samples()
	if len(samples) != 3 {
		t.Fatalf("Samples() len = %d, want 3", len(samples))
	}
	// Should be oldest first
	if samples[0].CPU != 10 || samples[1].CPU != 20 || samples[2].CPU != 30 {
		t.Errorf("Samples() order = %v, want [10 20 30]", samples)
	}
}

func TestResourceRing_SamplesOrderAfterWrap(t *testing.T) {
	r := NewResourceRing(3)
	now := time.Now()
	r.Add(ResourceSample{Time: now.Add(-5 * time.Second), CPU: 10})
	r.Add(ResourceSample{Time: now.Add(-4 * time.Second), CPU: 20})
	r.Add(ResourceSample{Time: now.Add(-3 * time.Second), CPU: 30})
	// Wrap around
	r.Add(ResourceSample{Time: now.Add(-2 * time.Second), CPU: 40})
	r.Add(ResourceSample{Time: now.Add(-1 * time.Second), CPU: 50})
	samples := r.Samples()
	if len(samples) != 3 {
		t.Fatalf("Samples() len = %d, want 3", len(samples))
	}
	// Should be oldest first: 30, 40, 50
	if samples[0].CPU != 30 || samples[1].CPU != 40 || samples[2].CPU != 50 {
		t.Errorf("Samples() after wrap = %v, want [30 40 50]", samples)
	}
}

func TestResourceRing_Reset(t *testing.T) {
	r := NewResourceRing(3)
	r.Add(ResourceSample{Time: time.Unix(1, 0), CPU: 10})
	r.Add(ResourceSample{Time: time.Unix(2, 0), CPU: 20})
	r.Reset()
	if r.Len() != 0 {
		t.Errorf("after Reset Len() = %d, want 0", r.Len())
	}
	if r.Samples() != nil {
		t.Errorf("after Reset Samples() = %v, want nil", r.Samples())
	}
	// Should be able to add after reset
	r.Add(ResourceSample{Time: time.Unix(3, 0), CPU: 30})
	if r.Len() != 1 {
		t.Errorf("after Reset and add Len() = %d, want 1", r.Len())
	}
}

func TestResourceRing_Last(t *testing.T) {
	r := NewResourceRing(3)
	sample, ok := r.Last()
	if ok {
		t.Error("empty ring Last() should return false")
	}
	if sample.CPU != 0 {
		t.Errorf("empty ring Last() CPU = %v, want 0", sample.CPU)
	}

	r.Add(ResourceSample{Time: time.Unix(1, 0), CPU: 10})
	r.Add(ResourceSample{Time: time.Unix(2, 0), CPU: 20})
	sample, ok = r.Last()
	if !ok {
		t.Error("non-empty ring Last() should return true")
	}
	if sample.CPU != 20 {
		t.Errorf("Last() CPU = %v, want 20", sample.CPU)
	}
}

func TestResourceRing_AddZeroCapacity(t *testing.T) {
	r := NewResourceRing(0)
	r.Add(ResourceSample{Time: time.Unix(1, 0), CPU: 10})
	// Cap() returns default for 0, so Add still works
	if r.Len() != 1 {
		t.Errorf("zero capacity ring Len() = %d, want 1 (uses default cap)", r.Len())
	}
}

func TestAverageOver_EmptySamples(t *testing.T) {
	now := time.Now()
	avg := AverageOver(nil, time.Minute, now)
	if avg.Samples != 0 || avg.CPU != 0 || avg.Mem != 0 || avg.NetRate != 0 {
		t.Errorf("AverageOver(nil) = %+v, want zero", avg)
	}

	avg = AverageOver([]ResourceSample{}, time.Minute, now)
	if avg.Samples != 0 {
		t.Errorf("AverageOver(empty) Samples = %d, want 0", avg.Samples)
	}
}

func TestAverageOver_ZeroWindow(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{{Time: now, CPU: 50, Mem: 60}}
	avg := AverageOver(samples, 0, now)
	if avg.Samples != 0 {
		t.Errorf("AverageOver(window=0) Samples = %d, want 0", avg.Samples)
	}
}

func TestAverageOver_SingleSample(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{{Time: now, CPU: 50.0, Mem: 60.0}}
	avg := AverageOver(samples, time.Minute, now)
	if avg.Samples != 1 {
		t.Errorf("Samples = %d, want 1", avg.Samples)
	}
	if avg.CPU != 50.0 {
		t.Errorf("CPU = %.1f, want 50.0", avg.CPU)
	}
	if avg.Mem != 60.0 {
		t.Errorf("Mem = %.1f, want 60.0", avg.Mem)
	}
	// NetRate should be 0 with only one sample
	if avg.NetRate != 0 {
		t.Errorf("NetRate = %.1f, want 0", avg.NetRate)
	}
}

func TestAverageOver_MultipleSamples(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now.Add(-2 * time.Minute), CPU: 10, Mem: 20, NetRx: 1000, NetTx: 500},
		{Time: now.Add(-1 * time.Minute), CPU: 30, Mem: 40, NetRx: 2000, NetTx: 1500},
		{Time: now, CPU: 50, Mem: 60, NetRx: 3000, NetTx: 2500},
	}
	avg := AverageOver(samples, 3*time.Minute, now)
	if avg.Samples != 3 {
		t.Errorf("Samples = %d, want 3", avg.Samples)
	}
	if avg.CPU != 30.0 {
		t.Errorf("CPU = %.1f, want 30.0", avg.CPU)
	}
	if avg.Mem != 40.0 {
		t.Errorf("Mem = %.1f, want 40.0", avg.Mem)
	}
	// NetRate: (3000-1000)+(2500-500) = 4000 bytes over 2 minutes = 4000/120 = 33.33 B/s
	expectedRate := 4000.0 / 120.0
	if avg.NetRate < expectedRate-1 || avg.NetRate > expectedRate+1 {
		t.Errorf("NetRate = %.2f, want ~%.2f", avg.NetRate, expectedRate)
	}
}

func TestAverageOver_WindowCutoff(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now.Add(-10 * time.Minute), CPU: 10, Mem: 20}, // Outside 5m window
		{Time: now.Add(-3 * time.Minute), CPU: 30, Mem: 40},
		{Time: now.Add(-1 * time.Minute), CPU: 50, Mem: 60},
	}
	avg := AverageOver(samples, 5*time.Minute, now)
	if avg.Samples != 2 {
		t.Errorf("Samples = %d, want 2 (one outside window)", avg.Samples)
	}
	if avg.CPU != 40.0 {
		t.Errorf("CPU = %.1f, want 40.0", avg.CPU)
	}
}

func TestAverageOver_NetRateCounterReset(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now.Add(-1 * time.Minute), NetRx: 1000, NetTx: 500},
		{Time: now, NetRx: 500, NetTx: 200}, // Counter reset (smaller values)
	}
	avg := AverageOver(samples, 2*time.Minute, now)
	// Should treat negative delta as 0
	if avg.NetRate < 0 {
		t.Errorf("NetRate should not be negative on counter reset: %.2f", avg.NetRate)
	}
}

func TestAveragesFor(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now.Add(-20 * time.Minute), CPU: 10, Mem: 20},
		{Time: now.Add(-10 * time.Minute), CPU: 30, Mem: 40},
		{Time: now.Add(-5 * time.Minute), CPU: 50, Mem: 60},
		{Time: now, CPU: 70, Mem: 80},
	}
	avgs := AveragesFor(samples, now)
	if len(avgs) != 3 {
		t.Fatalf("AveragesFor len = %d, want 3 (1m, 5m, 15m)", len(avgs))
	}
	// 1m window: only last sample
	if avgs[0].Samples != 1 || avgs[0].CPU != 70 || avgs[0].Mem != 80 {
		t.Errorf("1m avg = %+v, want Samples=1 CPU=70 Mem=80", avgs[0])
	}
	// 5m window: last 2 samples
	if avgs[1].Samples != 2 || avgs[1].CPU != 60 || avgs[1].Mem != 70 {
		t.Errorf("5m avg = %+v, want Samples=2 CPU=60 Mem=70", avgs[1])
	}
	// 15m window: last 3 samples
	if avgs[2].Samples != 3 || avgs[2].CPU != 50 || avgs[2].Mem != 60 {
		t.Errorf("15m avg = %+v, want Samples=3 CPU=50 Mem=60", avgs[2])
	}
}

func TestResourceAverages_Label(t *testing.T) {
	tests := []struct {
		window   time.Duration
		expected string
	}{
		{time.Minute, "1m"},
		{5 * time.Minute, "5m"},
		{15 * time.Minute, "15m"},
		{time.Hour, "1h"},
		{2 * time.Hour, "2h"},
	}
	for _, tt := range tests {
		t.Run(tt.window.String(), func(t *testing.T) {
			avg := ResourceAverages{Window: tt.window}
			if got := avg.Label(); got != tt.expected {
				t.Errorf("Label() = %q, want %q", got, tt.expected)
			}
		})
	}
}

func TestNetRateSeries(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now.Add(-2 * time.Second), NetRx: 100, NetTx: 50},
		{Time: now.Add(-1 * time.Second), NetRx: 300, NetTx: 150},
		{Time: now, NetRx: 600, NetTx: 300},
	}
	series := NetRateSeries(samples)
	if len(series) != 2 {
		t.Fatalf("NetRateSeries len = %d, want 2", len(series))
	}
	// First interval: (300-100)+(150-50) = 300 bytes over 1s = 300 B/s
	if series[0] != 300 {
		t.Errorf("series[0] = %.1f, want 300", series[0])
	}
	// Second interval: (600-300)+(300-150) = 450 bytes over 1s = 450 B/s
	if series[1] != 450 {
		t.Errorf("series[1] = %.1f, want 450", series[1])
	}
}

func TestNetRateSeries_Empty(t *testing.T) {
	if NetRateSeries(nil) != nil {
		t.Error("NetRateSeries(nil) should return nil")
	}
	if NetRateSeries([]ResourceSample{}) != nil {
		t.Error("NetRateSeries(empty) should return nil")
	}
	if NetRateSeries([]ResourceSample{{}}) != nil {
		t.Error("NetRateSeries(single) should return nil")
	}
}

func TestNetRateSeries_ZeroElapsed(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now, NetRx: 100, NetTx: 50},
		{Time: now, NetRx: 200, NetTx: 100}, // Same timestamp
	}
	series := NetRateSeries(samples)
	if len(series) != 1 {
		t.Fatalf("len = %d, want 1", len(series))
	}
	if series[0] != 0 {
		t.Errorf("series[0] = %.1f, want 0 (zero elapsed)", series[0])
	}
}

func TestNetRateSeries_CounterReset(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now.Add(-1 * time.Second), NetRx: 1000, NetTx: 500},
		{Time: now, NetRx: 100, NetTx: 50}, // Counter reset
	}
	series := NetRateSeries(samples)
	if len(series) != 1 {
		t.Fatalf("len = %d, want 1", len(series))
	}
	if series[0] != 0 {
		t.Errorf("series[0] = %.1f, want 0 (counter reset treated as 0)", series[0])
	}
}

func TestNormalizeSeries(t *testing.T) {
	series := []float64{10, 20, 30, 40, 50}
	normalized, peak := NormalizeSeries(series)
	if peak != 50 {
		t.Errorf("peak = %.1f, want 50", peak)
	}
	if len(normalized) != 5 {
		t.Fatalf("normalized len = %d, want 5", len(normalized))
	}
	// 10/50*100 = 20, 20/50*100 = 40, etc.
	expected := []float64{20, 40, 60, 80, 100}
	for i, v := range expected {
		if normalized[i] != v {
			t.Errorf("normalized[%d] = %.1f, want %.1f", i, normalized[i], v)
		}
	}
}

func TestNormalizeSeries_Empty(t *testing.T) {
	normalized, peak := NormalizeSeries([]float64{})
	if len(normalized) != 0 {
		t.Errorf("normalized len = %d, want 0", len(normalized))
	}
	if peak != 0 {
		t.Errorf("peak = %.1f, want 0", peak)
	}
}

func TestNormalizeSeries_AllZero(t *testing.T) {
	series := []float64{0, 0, 0}
	normalized, peak := NormalizeSeries(series)
	if peak != 0 {
		t.Errorf("peak = %.1f, want 0", peak)
	}
	for i, v := range normalized {
		if v != 0 {
			t.Errorf("normalized[%d] = %.1f, want 0", i, v)
		}
	}
}

func TestNormalizeSeries_NegativeValues(t *testing.T) {
	series := []float64{-10, 0, 10}
	normalized, peak := NormalizeSeries(series)
	if peak != 10 {
		t.Errorf("peak = %.1f, want 10", peak)
	}
	// -10/10*100 = -100, 0/10*100 = 0, 10/10*100 = 100
	expected := []float64{-100, 0, 100}
	for i, v := range expected {
		if normalized[i] != v {
			t.Errorf("normalized[%d] = %.1f, want %.1f", i, normalized[i], v)
		}
	}
}

func TestDockerCPUSeries(t *testing.T) {
	samples := []ResourceSample{
		{DockerCPU: 10}, {DockerCPU: 20}, {DockerCPU: 30},
	}
	series := DockerCPUSeries(samples)
	if len(series) != 3 {
		t.Fatalf("len = %d, want 3", len(series))
	}
	if series[0] != 10 || series[1] != 20 || series[2] != 30 {
		t.Errorf("series = %v, want [10 20 30]", series)
	}
}

func TestDockerMemSeries(t *testing.T) {
	samples := []ResourceSample{
		{DockerMem: 10}, {DockerMem: 20}, {DockerMem: 30},
	}
	series := DockerMemSeries(samples)
	if len(series) != 3 {
		t.Fatalf("len = %d, want 3", len(series))
	}
	if series[0] != 10 || series[1] != 20 || series[2] != 30 {
		t.Errorf("series = %v, want [10 20 30]", series)
	}
}

func TestContainerSampleFrom(t *testing.T) {
	now := time.Now()
	st := ContainerRealtimeStats{
		CPUPercent:  50.0,
		MemoryUsage: 512 * 1024 * 1024,  // 512 MB
		MemoryLimit: 1024 * 1024 * 1024, // 1 GB
		NetworkRx:   1000,
		NetworkTx:   500,
	}
	sample := ContainerSampleFrom(st, now)
	if sample.CPU != 50.0 {
		t.Errorf("CPU = %.1f, want 50.0", sample.CPU)
	}
	if sample.Mem != 50.0 {
		t.Errorf("Mem = %.1f, want 50.0 (512MB/1GB)", sample.Mem)
	}
	if sample.NetRx != 1000 || sample.NetTx != 500 {
		t.Errorf("NetRx/NetTx = %d/%d, want 1000/500", sample.NetRx, sample.NetTx)
	}
	if sample.Time != now {
		t.Errorf("Time = %v, want %v", sample.Time, now)
	}
}

func TestContainerSampleFrom_ZeroLimit(t *testing.T) {
	now := time.Now()
	st := ContainerRealtimeStats{
		CPUPercent:  50.0,
		MemoryUsage: 512 * 1024 * 1024,
		MemoryLimit: 0, // No limit
	}
	sample := ContainerSampleFrom(st, now)
	if sample.Mem != 0 {
		t.Errorf("Mem with zero limit = %.1f, want 0", sample.Mem)
	}
}

func TestFormatRate(t *testing.T) {
	tests := []struct {
		input    float64
		expected string
	}{
		{0, "0 B/s"},
		{-1, "0 B/s"},
		{500, "500 B/s"},
		{1024, "1.0 KB/s"},
		{1024 * 1024, "1.0 MB/s"},
		{1024 * 1024 * 1024, "1.0 GB/s"},
	}
	for _, tt := range tests {
		t.Run(tt.expected, func(t *testing.T) {
			if got := FormatRate(tt.input); got != tt.expected {
				t.Errorf("FormatRate(%.1f) = %q, want %q", tt.input, got, tt.expected)
			}
		})
	}
}

func TestResourceHistory_RingBufferOverflow(t *testing.T) {
	r := NewResourceRing(3)
	now := time.Now()

	r.Add(ResourceSample{Time: now.Add(-5 * time.Second), CPU: 10})
	r.Add(ResourceSample{Time: now.Add(-4 * time.Second), CPU: 20})
	r.Add(ResourceSample{Time: now.Add(-3 * time.Second), CPU: 30})
	if r.Len() != 3 {
		t.Fatalf("after 3 adds Len() = %d, want 3", r.Len())
	}

	r.Add(ResourceSample{Time: now.Add(-2 * time.Second), CPU: 40})
	if r.Len() != 3 {
		t.Fatalf("after 4th add (overflow) Len() = %d, want 3", r.Len())
	}
	samples := r.Samples()
	if len(samples) != 3 {
		t.Fatalf("Samples() len = %d, want 3", len(samples))
	}
	if samples[0].CPU != 20 || samples[1].CPU != 30 || samples[2].CPU != 40 {
		t.Errorf("overflow dropped oldest: got %v, want [20 30 40]", samples)
	}

	for i := 5; i <= 10; i++ {
		r.Add(ResourceSample{Time: now.Add(time.Duration(-10+i) * time.Second), CPU: float64(i * 10)})
	}
	samples = r.Samples()
	if len(samples) != 3 {
		t.Fatalf("after many overflows Len() = %d, want 3", r.Len())
	}
	want := []float64{80, 90, 100}
	for i, w := range want {
		if samples[i].CPU != w {
			t.Errorf("samples[%d].CPU = %v, want %v", i, samples[i].CPU, w)
		}
	}
}

func TestResourceHistory_WindowedAverages(t *testing.T) {
	now := time.Now()
	samples := []ResourceSample{
		{Time: now.Add(-20 * time.Minute), CPU: 10, Mem: 20, NetRx: 1000, NetTx: 500},
		{Time: now.Add(-15 * time.Minute), CPU: 20, Mem: 30, NetRx: 2000, NetTx: 1000},
		{Time: now.Add(-10 * time.Minute), CPU: 30, Mem: 40, NetRx: 3000, NetTx: 1500},
		{Time: now.Add(-5 * time.Minute), CPU: 40, Mem: 50, NetRx: 4000, NetTx: 2000},
		{Time: now.Add(-2 * time.Minute), CPU: 50, Mem: 60, NetRx: 5000, NetTx: 2500},
		{Time: now.Add(-1 * time.Minute), CPU: 60, Mem: 70, NetRx: 6000, NetTx: 3000},
		{Time: now, CPU: 70, Mem: 80, NetRx: 7000, NetTx: 3500},
	}

	avgs := AveragesFor(samples, now)
	if len(avgs) != 3 {
		t.Fatalf("AveragesFor len = %d, want 3", len(avgs))
	}

	if avgs[0].Window != time.Minute {
		t.Errorf("1m window = %v, want 1m", avgs[0].Window)
	}
	if avgs[1].Window != 5*time.Minute {
		t.Errorf("5m window = %v, want 5m", avgs[1].Window)
	}
	if avgs[2].Window != 15*time.Minute {
		t.Errorf("15m window = %v, want 15m", avgs[2].Window)
	}

	if avgs[0].Samples != 2 {
		t.Errorf("1m samples = %d, want 2 (last 2 samples)", avgs[0].Samples)
	}
	if avgs[0].CPU != 65.0 {
		t.Errorf("1m CPU avg = %.1f, want 65.0", avgs[0].CPU)
	}
	if avgs[0].Mem != 75.0 {
		t.Errorf("1m Mem avg = %.1f, want 75.0", avgs[0].Mem)
	}

	if avgs[1].Samples != 4 {
		t.Errorf("5m samples = %d, want 4", avgs[1].Samples)
	}
	if avgs[1].CPU != 55.0 {
		t.Errorf("5m CPU avg = %.1f, want 55.0", avgs[1].CPU)
	}
	if avgs[1].Mem != 65.0 {
		t.Errorf("5m Mem avg = %.1f, want 65.0", avgs[1].Mem)
	}

	if avgs[2].Samples != 6 {
		t.Errorf("15m samples = %d, want 6", avgs[2].Samples)
	}
	if avgs[2].CPU != 45.0 {
		t.Errorf("15m CPU avg = %.1f, want 45.0", avgs[2].CPU)
	}
	if avgs[2].Mem != 55.0 {
		t.Errorf("15m Mem avg = %.1f, want 55.0", avgs[2].Mem)
	}

	rate1m := avgs[0].NetRate
	if rate1m <= 0 {
		t.Errorf("1m NetRate should be positive, got %.2f", rate1m)
	}
	expectedRate1m := float64((7000-6000)+(3500-3000)) / 60.0
	if rate1m < expectedRate1m-5 || rate1m > expectedRate1m+5 {
		t.Errorf("1m NetRate = %.2f, want ~%.2f", rate1m, expectedRate1m)
	}
}
