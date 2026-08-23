// Package docker wraps the Docker Engine API and the docker/compose CLIs
// behind DockerService: every UI interaction becomes an async tea.Cmd that
// resolves into a typed message (ContainersLoadedMsg, ActionResultMsg, ...).
// The SDK client is abstracted as DockerClient so tests can mock it.
package docker
