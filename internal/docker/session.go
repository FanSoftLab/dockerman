package docker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/pkg/stdcopy"
)

// longOpTimeout bounds operations whose duration depends on data size: prunes,
// pulls, builds, archives and file copies. It only guards against a hung
// daemon. A tight limit would cut off a large but healthy operation.
const longOpTimeout = 30 * time.Minute

// api returns the current engine client. Commands run on their own goroutines
// while a context switch can replace the client.
func (d *DockerService) api() DockerClient {
	d.cliMu.RLock()
	defer d.cliMu.RUnlock()
	return d.cli
}

// switchClient points the service and the engine CLI at another daemon. Both
// must change together, or prunes run on a different host than the UI shows.
func (d *DockerService) switchClient(cli DockerClient, host string) {
	d.cliMu.Lock()
	d.cli = cli
	setRuntimeHost(host)
	d.cliMu.Unlock()

	d.InvalidateSystemDFCache()
	d.volSizeMu.Lock()
	d.volSizeCache = nil
	d.volSizeMu.Unlock()
}

// execInspector is satisfied by *client.Client without widening DockerClient.
type execInspector interface {
	ContainerExecInspect(ctx context.Context, execID string) (container.ExecInspect, error)
}

// runInContainer runs argv in a container, waits for it to end and reports a
// non-zero exit code as an error. No shell is involved.
func (d *DockerService) runInContainer(ctx context.Context, id string, argv ...string) error {
	cli := d.api()
	created, err := cli.ContainerExecCreate(ctx, id, ExecConfig{Cmd: argv, AttachStdout: true, AttachStderr: true})
	if err != nil {
		return err
	}
	resp, err := cli.ContainerExecAttach(ctx, created.ID, ExecStartCheck{})
	if err != nil {
		return err
	}
	if resp.Conn != nil {
		defer resp.Close()
		// The hijacked connection ignores ctx, so a hung command needs this.
		defer context.AfterFunc(ctx, func() { _ = resp.Conn.Close() })()
	}
	var out bytes.Buffer
	if _, err := stdcopy.StdCopy(&out, &out, resp.Reader); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("read command output: %w", err)
	}
	insp, ok := cli.(execInspector)
	if !ok {
		return nil
	}
	state, err := insp.ContainerExecInspect(ctx, created.ID)
	if err != nil {
		return err
	}
	if state.ExitCode != 0 {
		return fmt.Errorf("%s: exit code %d: %s", argv[0], state.ExitCode, strings.TrimSpace(out.String()))
	}
	return nil
}

// drainPull reads a pull stream to its end. The daemon reports most pull
// failures inside the stream, after the request itself succeeded.
func drainPull(r io.Reader) error {
	dec := json.NewDecoder(r)
	for {
		var ev pullProgress
		if err := dec.Decode(&ev); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return fmt.Errorf("read pull progress: %w", err)
		}
		if ev.Error != "" {
			return errors.New(ev.Error)
		}
	}
}
