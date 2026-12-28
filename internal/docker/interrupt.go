package docker

import (
	"context"
	"crypto/rand"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// InterruptGrace is how long an interrupted command may take to end by itself.
const InterruptGrace = 5 * time.Second

// interruptible makes cmd end through SIGINT when its context ends. Compose
// and buildx then stop their own work. A kill would leave it running.
func interruptible(cmd *exec.Cmd) *exec.Cmd {
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = InterruptGrace
	return cmd
}

// contextReader stops a local copy when the context ends.
type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (c contextReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

// writeWhole creates path only if write succeeds. An interrupted write leaves
// no partial file, and keeps the file that was there before.
func writeWhole(path string, mode os.FileMode, write func(io.Writer) error) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".partial-*")
	if err != nil {
		return err
	}
	err = write(f)
	_ = f.Chmod(mode) // some file systems have no modes; the default is stricter
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// archiveScript packs /data into /backup/<name>. The container user can own a
// file that the host user cannot delete, so the script removes its own partial
// archive. The trap runs only while the shell waits, hence the background job.
func archiveScript(name, partial string) string {
	return fmt.Sprintf(`p=/backup/%s
trap 'kill $! 2>/dev/null; rm -f "$p"; exit 130' INT TERM
tar czf "$p" -C /data . & wait $! && mv -f "$p" /backup/%s || { rm -f "$p"; exit 1; }`,
		ShellQuote(partial), ShellQuote(name))
}

// archiveVolume writes a volume to hostDir/name through a helper container.
func archiveVolume(ctx context.Context, volumeName, hostDir, name string) (string, error) {
	id := strings.ToLower(rand.Text()[:12])
	helper := "dockerman-archive-" + id
	out, err := CommandContext(ctx, "run", "--rm", "--name", helper,
		"-v", volumeName+":/data:ro",
		"-v", hostDir+":/backup",
		volumeHelperImage, "sh", "-c", archiveScript(name, "."+name+".partial-"+id)).CombinedOutput()
	if ctx.Err() != nil {
		// The container can outlive the CLI that started it.
		clean, cancel := context.WithTimeout(context.Background(), InterruptGrace)
		defer cancel()
		_ = CommandContext(clean, "stop", "-t", "2", helper).Run()
	}
	return string(out), err
}

// OutputTail keeps the last lines that a long-running command wrote.
type OutputTail struct {
	mu   sync.Mutex
	text string
}

const outputTailBytes = 16 * 1024

func (t *OutputTail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.text += string(p)
	if extra := len(t.text) - outputTailBytes; extra > 0 {
		t.text = t.text[extra:]
	}
	return len(p), nil
}

// Lines returns at most n of the last lines.
func (t *OutputTail) Lines(n int) []string {
	t.mu.Lock()
	text := strings.TrimSpace(t.text)
	t.mu.Unlock()
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	return lines[max(0, len(lines)-n):]
}
