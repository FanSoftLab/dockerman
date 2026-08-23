// Package ui is dockerman's terminal interface: a Bubble Tea model whose
// Update turns messages into state changes and whose View renders the whole
// frame (sidebar, workspace tabs, footer). Rendering is split by concern —
// update.go drives the loop, messages_*.go handle per-domain payloads,
// section_keys.go routes shortcuts, modal_* covers dialogs.
package ui
