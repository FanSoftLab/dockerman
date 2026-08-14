package main

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	model := NewModel()

	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM, syscall.SIGINT)

	go func() {
		<-sigChan
		model.savePrefs()
		if model.dockerService != nil && model.dockerService.cli != nil {
			ResetAllContainerLimits(model.dockerService.cli)
		}
		os.Exit(0)
	}()

	p := tea.NewProgram(model, tea.WithAltScreen(), tea.WithMouseCellMotion())

	if _, err := p.Run(); err != nil {
		fmt.Printf("Error running dockerman application: %v\n", err)
		model.savePrefs()
		if model.dockerService != nil && model.dockerService.cli != nil {
			ResetAllContainerLimits(model.dockerService.cli)
		}
		os.Exit(1)
	}

	model.savePrefs()
	if model.dockerService != nil && model.dockerService.cli != nil {
		ResetAllContainerLimits(model.dockerService.cli)
	}
}
