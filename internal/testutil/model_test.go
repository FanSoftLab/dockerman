// Package testutil provides testing utilities for dockerman unit tests.
package testutil

import (
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/ui"
)

// NewTestModel creates a new UI Model with a mocked DockerService for testing.
// This allows unit testing without requiring a Docker daemon.
func NewTestModel(mockClient *MockDockerClient) *ui.Model {
	dockerService, err := docker.NewDockerService(mockClient)
	if err != nil {
		panic("failed to create test docker service: " + err.Error())
	}
	model := ui.NewModel()
	// Note: In real usage, the model would need the dockerService injected
	// For now, we return the basic model for testing helpers
	_ = dockerService
	return model
}

// RunTestUpdate executes the model's Update function with the given message
// and returns the resulting model and command. This is a helper for testing
// the update loop in isolation.
func RunTestUpdate(model *ui.Model, msg tea.Msg) (*ui.Model, tea.Cmd) {
	updatedModel, cmd := model.Update(msg)
	return updatedModel.(*ui.Model), cmd
}

// AssertViewContains checks if the model's View() output contains all
// the given substrings. It fails the test if any substring is not found.
func AssertViewContains(t *testing.T, model *ui.Model, substrings ...string) {
	t.Helper()
	view := model.View()
	for _, substr := range substrings {
		if !strings.Contains(view, substr) {
			t.Errorf("View does not contain %q\nView:\n%s", substr, view)
		}
	}
}

// AssertViewNotContains checks that the model's View() output does NOT contain
// any of the given substrings. It fails the test if any substring is found.
func AssertViewNotContains(t *testing.T, model *ui.Model, substrings ...string) {
	t.Helper()
	view := model.View()
	for _, substr := range substrings {
		if strings.Contains(view, substr) {
			t.Errorf("View unexpectedly contains %q\nView:\n%s", substr, view)
		}
	}
}

// AssertViewMatches checks if the model's View() output matches a regex pattern.
func AssertViewMatches(t *testing.T, model *ui.Model, pattern string) {
	t.Helper()
	view := model.View()
	if !regexp.MustCompile(pattern).MatchString(view) {
		t.Errorf("View does not match pattern %q\nView:\n%s", pattern, view)
	}
}

// RunTestInit runs the model's Init() command and returns any messages produced.
// This is useful for testing initialization sequences.
func RunTestInit(model *ui.Model) []tea.Msg {
	cmd := model.Init()
	if cmd == nil {
		return nil
	}
	return runCmd(cmd)
}

// runCmd executes a tea.Cmd and collects all messages it produces.
func runCmd(cmd tea.Cmd) []tea.Msg {
	var msgs []tea.Msg
	msg := cmd()
	for msg != nil {
		msgs = append(msgs, msg)
		break
	}
	return msgs
}

// FeedMessages feeds a sequence of messages to the model's Update function,
// returning the final model state. Useful for testing multi-step interactions.
func FeedMessages(model *ui.Model, msgs ...tea.Msg) *ui.Model {
	for _, msg := range msgs {
		model, _ = RunTestUpdate(model, msg)
	}
	return model
}
