package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"dockerman/internal/docker"
	"dockerman/internal/domain"
)

// editorTab stands for a tab in the editor. The textarea widget replaces real
// tabs with spaces, which breaks files such as Makefiles.
const editorTab = "⇥"

// encodeForEditor converts file content to editor text. ok is false when the
// widget cannot hold the content without changing it (too many lines, control
// characters, mixed line endings): a save would then damage the file.
func encodeForEditor(content string) (text string, crlf, ok bool) {
	if strings.Contains(content, editorTab) {
		return "", false, false
	}
	text = content
	if n := strings.Count(text, "\r\n"); n > 0 && n == strings.Count(text, "\n") {
		crlf = true
		text = strings.ReplaceAll(text, "\r\n", "\n")
	}
	text = strings.ReplaceAll(text, "\t", editorTab)
	ta := newModalTextArea(text)
	return text, crlf, ta.Value() == text
}

func decodeFromEditor(text string, crlf bool) string {
	text = strings.ReplaceAll(text, editorTab, "\t")
	if crlf {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}

// editorFileMsg carries the content for one opening of the editor. The user can
// close the editor and open another file before the first one arrives.
type editorFileMsg struct {
	seq int
	docker.FileContentLoadedMsg
}

// openEditor shows the editor and starts to load its file.
func (m *Model) openEditor(form domain.EditFileForm) tea.Cmd {
	m.editFileForm = form
	m.activeModal = domain.ModalEditFile
	m.lastModalInit = domain.ModalNone
	m.editorSeq++
	seq := m.editorSeq
	read := m.dockerService.ReadFileContentCmd(form.FilePath, form.IsContainer, form.ContainerID)
	return func() tea.Msg {
		msg, _ := read().(docker.FileContentLoadedMsg)
		return editorFileMsg{seq: seq, FileContentLoadedMsg: msg}
	}
}

// loadEditor puts a file into the open editor. Any problem closes the editor:
// a save from an empty or partial editor would overwrite the real file.
func (m *Model) loadEditor(msg editorFileMsg) {
	form := &m.editFileForm
	if form.Loaded || msg.seq != m.editorSeq || m.activeModal != domain.ModalEditFile {
		return
	}
	reject := func(reason string) {
		m.activeModal = domain.ModalNone
		m.lastModalInit = domain.ModalNone
		m.volumeBrowseReturn = false
		m.notifyError("Cannot edit " + form.FilePath + ": " + reason)
	}
	switch {
	case msg.Err != nil:
		reject(msg.Err.Error())
		return
	case msg.Truncated:
		reject("the file is larger than 1 MiB. Use an external editor")
		return
	case isBinaryContent(msg.Content):
		reject("the file is binary")
		return
	}
	text, crlf, ok := encodeForEditor(msg.Content)
	if !ok {
		reject("the editor cannot keep its exact content. Use an external editor")
		return
	}
	form.Content, form.CRLF, form.Loaded = text, crlf, true
	m.modalTextArea = newModalTextArea(text)
	m.modalInputs = nil
	m.lastModalInit = domain.ModalEditFile
}
