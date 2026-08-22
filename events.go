package main

import (
	"context"
	"time"

	"github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types"
)

// EventsStreamStartedMsg is emitted when the event stream opens; it hands the
// model the channel to keep reading from.
type EventsStreamStartedMsg struct {
	Ch  <-chan DockerEvent
	Gen int
}

// EventsStreamEndedMsg is emitted when the event stream channel closes.
type EventsStreamEndedMsg struct {
	Gen int
}

// EventsStreamChunkMsg carries one batch of decoded events.
type EventsStreamChunkMsg struct {
	Events []DockerEvent
	Gen    int
	Err    error
}

// StreamEventsCmd opens a Docker events stream and pushes decoded events over a
// channel, mirroring the log-streaming lifecycle (context-cancellable via
// stopCh, deduplicated so no goroutine leaks). Filters is an optional
// filters.Args built from the events filter modal.
func (d *DockerService) StreamEventsCmd(stopCh <-chan struct{}, gen int, f types.EventsOptions) tea.Cmd {
	return func() tea.Msg {
		if err := d.ensureClient(); err != nil {
			return EventsStreamChunkMsg{Gen: gen, Err: err}
		}
		ctx, cancel := context.WithCancel(context.Background())
		ch := make(chan DockerEvent, 500)

		go func() {
			defer close(ch)
			defer cancel()

			msgs, errs := d.cli.Events(ctx, f)
			for {
				select {
				case <-stopCh:
					return
				case <-ctx.Done():
					return
				case err, ok := <-errs:
					if ok && err != nil {
						// Surface once; keep streaming until cancelled.
						select {
						case ch <- DockerEvent{Raw: "error: " + err.Error()}:
						default:
						}
					}
					if !ok {
						return
					}
				case m, ok := <-msgs:
					if !ok {
						return
					}
					ev := DockerEvent{
						Type:   string(m.Type),
						Action: string(m.Action),
						Scope:  m.Scope,
						Time:   time.Unix(m.Time, m.TimeNano),
					}
					if m.Actor.ID != "" {
						ev.Actor = m.Actor.Attributes["name"]
						if ev.Actor == "" {
							ev.Actor = m.Actor.ID
						}
					}
					raw := string(m.Type) + " " + string(m.Action)
					if ev.Actor != "" {
						raw += " " + ev.Actor
					}
					ev.Raw = raw
					// Non-blocking send; drop if buffer full.
					select {
					case ch <- ev:
					default:
					}
				}
			}
		}()

		return EventsStreamStartedMsg{Ch: ch, Gen: gen}
	}
}

// readEventsStreamCmd blocks until at least one event arrives, then drains
// whatever else is already buffered so bursts are delivered as a single chunk.
// The model re-arms this after every chunk to keep the list live. Blocking (as
// opposed to polling) is what keeps this listener free of busy-waiting, exactly
// like the log-stream listener.
func (d *DockerService) readEventsStreamCmd(ch <-chan DockerEvent, gen int) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return EventsStreamEndedMsg{Gen: gen}
		}
		batch := []DockerEvent{ev}
		// Opportunistically drain the buffer without blocking.
		for len(batch) < 64 {
			select {
			case next, more := <-ch:
				if !more {
					return EventsStreamChunkMsg{Events: batch, Gen: gen}
				}
				batch = append(batch, next)
			default:
				return EventsStreamChunkMsg{Events: batch, Gen: gen}
			}
		}
		return EventsStreamChunkMsg{Events: batch, Gen: gen}
	}
}

// stopEventStream cancels a running event stream by closing its stop channel.
func (m *Model) stopEventStream() {
	if m.eventStopCh != nil {
		close(m.eventStopCh)
		m.eventStopCh = nil
	}
	m.eventStreamCh = nil
}

// EventsFilterOpts is the live filter applied to the events stream, mapped onto
// docker's events filters by Model.buildEventsOptions.
type EventsFilterOpts struct {
	Container string
	Image     string
	Network   string
	Volume    string
	Service   string
	Type      string
}

// eventBufferCap bounds the in-memory event list so a busy daemon cannot grow
// the model without limit. It matches the channel capacity.
const eventBufferCap = 500
