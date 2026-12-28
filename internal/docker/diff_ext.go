// diff_ext.go — : read-only file diff between a local file and a
// container file (or any two text blobs). The diff itself is pure so it can be
// unit-tested without a Docker daemon.

package docker

import "dockerman/internal/domain"

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// DiffMaxLines bounds the LCS table so diffing a huge file cannot allocate an
// unbounded matrix (the table is O(n*m)). Longer inputs are truncated and the
// result is flagged so the UI can say so.
const DiffMaxLines = 1200

// DiffKind classifies one rendered diff row.
type DiffKind int

const (
	// DiffEqual means both sides carry the same line.
	DiffEqual DiffKind = iota
	// DiffAdd means the line only exists on the right side.
	DiffAdd
	// DiffDelete means the line only exists on the left side.
	DiffDelete
	// DiffChange pairs a deletion with the insertion that replaced it, which is
	// what makes the side-by-side view readable.
	DiffChange
)

// DiffLine is one row of the rendered diff. LeftNum/RightNum are 1-based line
// numbers (0 when the row has no counterpart on that side).
type DiffLine struct {
	Kind     DiffKind
	LeftNum  int
	RightNum int
	Left     string
	Right    string
}

// DiffResult is the full comparison of two line sets.
type DiffResult struct {
	Lines       []DiffLine
	Added       int
	Removed     int
	Changed     int
	ChangedKeys []string
	Truncated   bool
}

// Identical reports whether the two inputs matched line for line.
func (r DiffResult) Identical() bool {
	return r.Added == 0 && r.Removed == 0 && r.Changed == 0
}

// Summary renders the short, user-facing "what changed" line, e.g.
// "~1 +2 -0  changed: DB_HOST". Keys are surfaced because config/env files are
// the common case for this modal.
func (r DiffResult) Summary() string {
	if r.Identical() {
		return "files are identical"
	}
	out := fmt.Sprintf("%d changed  +%d added  -%d removed", r.Changed, r.Added, r.Removed)
	if len(r.ChangedKeys) > 0 {
		out += "  •  changed: " + strings.Join(r.ChangedKeys, ", ")
	}
	if r.Truncated {
		out += "  (truncated)"
	}
	return out
}

// splitDiffLines splits a text blob into lines without keeping a trailing empty
// line produced by the final newline.
func SplitDiffLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// diffKeyRe matches the "KEY=value" and "key: value" shapes used by .env,
// ini and YAML-ish config files so the summary can name what changed.
var diffKeyRe = regexp.MustCompile(`^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_.\-]*)\s*[:=]`)

// diffLineKey extracts the configuration key a line assigns, if any.
func DiffLineKey(line string) (string, bool) {
	m := diffKeyRe.FindStringSubmatch(line)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// ComputeLineDiff computes a line-level diff using a longest-common-subsequence
// walk, then pairs adjacent delete/insert runs into "changed" rows.
func ComputeLineDiff(left, right []string) DiffResult {
	var res DiffResult
	if len(left) > DiffMaxLines {
		left = left[:DiffMaxLines]
		res.Truncated = true
	}
	if len(right) > DiffMaxLines {
		right = right[:DiffMaxLines]
		res.Truncated = true
	}

	n, m := len(left), len(right)
	// tbl[i*(m+1)+j] = LCS length of left[i:] vs right[j:]. A flat slice keeps
	// the allocation to a single block.
	tbl := make([]int32, (n+1)*(m+1))
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if left[i] == right[j] {
				tbl[i*(m+1)+j] = tbl[(i+1)*(m+1)+j+1] + 1
				continue
			}
			a, b := tbl[(i+1)*(m+1)+j], tbl[i*(m+1)+j+1]
			if a >= b {
				tbl[i*(m+1)+j] = a
			} else {
				tbl[i*(m+1)+j] = b
			}
		}
	}

	// Walk the table forward, emitting raw equal/delete/insert rows.
	var raw []DiffLine
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && left[i] == right[j]:
			raw = append(raw, DiffLine{Kind: DiffEqual, LeftNum: i + 1, RightNum: j + 1, Left: left[i], Right: right[j]})
			i++
			j++
		case i < n && (j == m || tbl[(i+1)*(m+1)+j] >= tbl[i*(m+1)+j+1]):
			// Deletions are emitted before insertions so a replacement always
			// appears as a delete-run followed by an insert-run, which is what
			// pairDiffRuns folds into "changed" rows.
			raw = append(raw, DiffLine{Kind: DiffDelete, LeftNum: i + 1, Left: left[i]})
			i++
		default:
			raw = append(raw, DiffLine{Kind: DiffAdd, RightNum: j + 1, Right: right[j]})
			j++
		}
	}

	res.Lines = pairDiffRuns(raw)
	seen := map[string]bool{}
	for _, l := range res.Lines {
		switch l.Kind {
		case DiffAdd:
			res.Added++
		case DiffDelete:
			res.Removed++
		case DiffChange:
			res.Changed++
		}
		if l.Kind == DiffEqual {
			continue
		}
		for _, cand := range []string{l.Left, l.Right} {
			key, ok := DiffLineKey(cand)
			if !ok || seen[key] {
				continue
			}
			seen[key] = true
			if len(res.ChangedKeys) < 12 {
				res.ChangedKeys = append(res.ChangedKeys, key)
			}
		}
	}
	return res
}

// pairDiffRuns merges a run of deletions immediately followed by a run of
// insertions into paired "changed" rows (leftovers stay pure add/delete rows).
func pairDiffRuns(raw []DiffLine) []DiffLine {
	var out []DiffLine
	for i := 0; i < len(raw); {
		if raw[i].Kind != DiffDelete {
			out = append(out, raw[i])
			i++
			continue
		}
		// Collect the delete run, then the insert run that follows it.
		delStart := i
		for i < len(raw) && raw[i].Kind == DiffDelete {
			i++
		}
		dels := raw[delStart:i]
		insStart := i
		for i < len(raw) && raw[i].Kind == DiffAdd {
			i++
		}
		ins := raw[insStart:i]

		k := 0
		for ; k < len(dels) && k < len(ins); k++ {
			out = append(out, DiffLine{
				Kind:     DiffChange,
				LeftNum:  dels[k].LeftNum,
				RightNum: ins[k].RightNum,
				Left:     dels[k].Left,
				Right:    ins[k].Right,
			})
		}
		out = append(out, dels[k:]...)
		if k < len(ins) {
			out = append(out, ins[k:]...)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Model-facing state + command
// ---------------------------------------------------------------------------

// FileDiffData is the state backing domain.ModalDiff. It is read-only: the modal never
// writes either side back.
type FileDiffData struct {
	LeftLabel  string
	RightLabel string
	LeftPath   string
	RightPath  string
	Result     DiffResult
	SideBySide bool
	Offset     int
	Loading    bool
	Err        string
}

// FileDiffMsg carries both file bodies fetched for a diff.
type FileDiffMsg struct {
	LocalPath     string
	ContainerPath string
	ContainerID   string
	Local         string
	Container     string
	Err           error
}

// FileDiffCmd reads a local file and a container file so they can be compared.
// Both reads are capped by the shared file readers (1 MiB), and the command is
// strictly read-only.
func (d *DockerService) FileDiffCmd(localPath, containerPath, containerID string) tea.Cmd {
	return func() tea.Msg {
		msg := FileDiffMsg{LocalPath: localPath, ContainerPath: containerPath, ContainerID: containerID}

		local, cut, err := readLocalFileContent(localPath)
		if err != nil {
			msg.Err = fmt.Errorf("local %s: %w", localPath, err)
			return msg
		}
		msg.Local = local
		if cut {
			msg.Local += TruncationNote
		}

		if err := d.ensureClient(); err != nil {
			msg.Err = err
			return msg
		}
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		remote, cut, err := d.readContainerFileContent(ctx, containerID, containerPath)
		if err != nil {
			msg.Err = fmt.Errorf("container %s: %w", containerPath, err)
			return msg
		}
		msg.Container = remote
		if cut {
			msg.Container += TruncationNote
		}
		return msg
	}
}

// ---------------------------------------------------------------------------
// Pane pairing
// ---------------------------------------------------------------------------

// diffFileAt returns the selected, diffable (non-directory) file of a pane.
func diffFileAt(files []domain.FileItem, idx int) (domain.FileItem, bool) {
	if idx < 0 || idx >= len(files) {
		return domain.FileItem{}, false
	}
	f := files[idx]
	if f.IsDir || f.Name == ".." {
		return domain.FileItem{}, false
	}
	return f, true
}

// diffPaneHasFile reports whether a pane lists a regular file with this name.
func diffPaneHasFile(files []domain.FileItem, name string) bool {
	for _, f := range files {
		if f.Name == name && !f.IsDir {
			return true
		}
	}
	return false
}

// pairDiffTargets decides which local and container file the [D] shortcut
// compares. The focused pane's selection wins and is matched by name in the
// other pane; otherwise the explicit selection in each pane is paired.
func PairDiffTargets(localFiles, containerFiles []domain.FileItem, localIdx, containerIdx int, focus domain.FocusArea) (localName, containerName string, ok bool) {
	local, hasLocal := diffFileAt(localFiles, localIdx)
	cont, hasCont := diffFileAt(containerFiles, containerIdx)

	if focus == domain.FocusFilePaneContainer && hasCont && diffPaneHasFile(localFiles, cont.Name) {
		return cont.Name, cont.Name, true
	}
	if hasLocal && diffPaneHasFile(containerFiles, local.Name) {
		return local.Name, local.Name, true
	}
	if hasCont && diffPaneHasFile(localFiles, cont.Name) {
		return cont.Name, cont.Name, true
	}
	if hasLocal && hasCont {
		return local.Name, cont.Name, true
	}
	return "", "", false
}
