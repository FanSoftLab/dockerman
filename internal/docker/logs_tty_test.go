package docker

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/docker/docker/api/types"
	"github.com/docker/docker/api/types/container"
	"github.com/stretchr/testify/mock"

	"dockerman/internal/domain"
)

// framedLog builds a multiplexed (non-TTY) stdout stream payload: an 8-byte
// header per frame followed by the raw text.
func framedLog(text string) []byte {
	out := []byte{0x01, 0, 0, 0}
	n := len(text)
	out = append(out, byte(n>>24), byte(n>>16), byte(n>>8), byte(n))
	return append(out, []byte(text)...)
}

func drainChunks(t *testing.T, ch <-chan LogChunkMsg, wait time.Duration) ([]string, error) {
	t.Helper()
	var lines []string
	var err error
	deadline := time.After(wait)
	for {
		select {
		case msg, ok := <-ch:
			if !ok {
				return lines, err
			}
			if msg.Err != nil {
				err = msg.Err
			}
			lines = append(lines, msg.Lines...)
		case <-deadline:
			return lines, err
		}
	}
}

func ttyJSON(tty bool) types.ContainerJSON {
	return types.ContainerJSON{Config: &container.Config{Tty: tty}}
}

// A TTY container streams raw bytes; the frame demuxer must be bypassed or
// every line is swallowed and the log view stays empty forever.
func TestStreamContainerLogsTTYUsesRawPath(t *testing.T) {
	mc := new(MockDockerClient)
	d, err := NewDockerService(mc)
	if err != nil {
		t.Fatalf("service construction failed: %v", err)
	}

	raw := "line-one\nline-two\nline-three\n"
	mc.On("ContainerInspect", mock.Anything, "c1").
		Return(ttyJSON(true), nil).Once()
	mc.On("ContainerLogs", mock.Anything, "c1", mock.Anything).
		Return(io.NopCloser(strings.NewReader(raw)), nil).Once()

	stop := make(chan struct{})
	defer close(stop)

	started, ok := d.StreamContainerLogsCmd("c1", "tty-box", stop, 1, domain.LogFilterState{})().(LogStreamStartedMsg)
	if !ok {
		t.Fatalf("expected LogStreamStartedMsg")
	}
	lines, err := drainChunks(t, started.Ch, 2*time.Second)
	if err != nil {
		t.Fatalf("stream error: %v", err)
	}
	if len(lines) != 3 || lines[0] != "line-one" || lines[2] != "line-three" {
		t.Errorf("TTY stream lines = %v, want the three raw lines", lines)
	}
	mc.AssertExpectations(t)
}

// Non-TTY containers keep going through the multiplexed-frame demuxer.
func TestStreamContainerLogsNonTTYDemuxesFrames(t *testing.T) {
	mc := new(MockDockerClient)
	d, err := NewDockerService(mc)
	if err != nil {
		t.Fatalf("service construction failed: %v", err)
	}

	var payload []byte
	payload = append(payload, framedLog("frame-a\n")...)
	payload = append(payload, framedLog("frame-b\n")...)
	mc.On("ContainerInspect", mock.Anything, "c2").
		Return(ttyJSON(false), nil).Once()
	mc.On("ContainerLogs", mock.Anything, "c2", mock.Anything).
		Return(io.NopCloser(strings.NewReader(string(payload))), nil).Once()

	stop := make(chan struct{})
	defer close(stop)

	started, ok := d.StreamContainerLogsCmd("c2", "plain-box", stop, 1, domain.LogFilterState{})().(LogStreamStartedMsg)
	if !ok {
		t.Fatalf("expected LogStreamStartedMsg")
	}
	lines, err := drainChunks(t, started.Ch, 2*time.Second)
	if err != nil {
		t.Fatalf("stream error: %v", err)
	}
	if len(lines) != 2 || lines[0] != "frame-a" || lines[1] != "frame-b" {
		t.Errorf("demuxed lines = %v, want [frame-a frame-b]", lines)
	}
	mc.AssertExpectations(t)
}

// When the inspect probe fails the demuxed layout is assumed, never a panic
// or an empty view.
func TestContainerIsTTYInspectErrorAssumesMultiplexed(t *testing.T) {
	mc := new(MockDockerClient)
	d, err := NewDockerService(mc)
	if err != nil {
		t.Fatalf("service construction failed: %v", err)
	}
	mc.On("ContainerInspect", mock.Anything, "gone").Return(types.ContainerJSON{}, context.DeadlineExceeded).Once()
	if d.containerIsTTY(context.Background(), "gone") {
		t.Error("inspect failure must default to non-TTY")
	}
	mc.AssertExpectations(t)
}
