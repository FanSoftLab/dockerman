package docker

import (
	"context"
	"io"
	"reflect"
	"testing"
	"time"
)

// chunkReader returns one chunk per Read call.
type chunkReader struct{ chunks []string }

func (r *chunkReader) Read(p []byte) (int, error) {
	if len(r.chunks) == 0 {
		return 0, io.EOF
	}
	n := copy(p, r.chunks[0])
	r.chunks = r.chunks[1:]
	return n, nil
}

func TestPumpLogStreamJoinsSplitLines(t *testing.T) {
	r := &chunkReader{chunks: []string{"first li", "ne\r", "\nsecond\nthi", "rd"}}
	var got []string
	pumpLogStream(context.Background(), r, true, func(lines []string) bool {
		got = append(got, lines...)
		return true
	})
	want := []string{"first line", "second", "third"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestPumpLogStreamBatches checks that a burst of reads reaches the UI in a
// few batches, not one message per read.
func TestPumpLogStreamBatches(t *testing.T) {
	var chunks []string
	for i := 0; i < 500; i++ {
		chunks = append(chunks, "line\n")
	}
	r := &chunkReader{chunks: chunks}
	batches, lines := 0, 0
	start := time.Now()
	pumpLogStream(context.Background(), r, true, func(l []string) bool {
		batches++
		lines += len(l)
		return true
	})
	if lines != 500 {
		t.Fatalf("got %d lines, want 500", lines)
	}
	if batches > 5 {
		t.Errorf("500 reads produced %d batches; they must be coalesced", batches)
	}
	if time.Since(start) > time.Second {
		t.Errorf("pump took %v", time.Since(start))
	}
}
