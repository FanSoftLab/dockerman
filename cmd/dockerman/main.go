// Command dockerman is a terminal UI for managing Docker containers, images,
// volumes, networks and compose stacks on the local daemon. Run it inside a
// TTY; press q to quit, ? for context help, Ctrl+K for the command palette.
package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/ui"
)

func main() {
	model := ui.NewModel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		<-sigChan
		model.Shutdown()
		model.SavePrefs()
		model.ResetContainerLimits()
		os.Exit(0)
	}()

	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())

	if _, err := p.Run(); err != nil {
		fmt.Printf("Error running dockerman application: %v\n", err)
		model.StopTasks()
		model.SavePrefs()
		model.ResetContainerLimits()
		os.Exit(1)
	}

	model.StopTasks()
	model.SavePrefs()
	model.ResetContainerLimits()
}
