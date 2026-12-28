package docker

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// extractTar writes a container archive below localDir and returns the number
// of items written. The archive is untrusted: os.Root refuses every path that
// leaves localDir, including one that goes through a symlink which an earlier
// entry or an earlier download planted there.
func extractTar(r io.Reader, localDir string) (int, error) {
	root, err := os.OpenRoot(localDir)
	if err != nil {
		return 0, err
	}
	defer closeWithLog(root)

	count := 0
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return count, nil
		}
		if err != nil {
			return count, err
		}
		name := filepath.FromSlash(path.Clean(hdr.Name))
		if name == "." {
			continue
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			// The owner bits keep a read-only directory fillable.
			err = root.MkdirAll(name, fs.FileMode(hdr.Mode).Perm()|0o700)
		case tar.TypeReg:
			err = writeRootFile(root, name, tr, fs.FileMode(hdr.Mode).Perm())
		case tar.TypeSymlink:
			if err = removeNonDir(root, name); err == nil {
				err = root.Symlink(hdr.Linkname, name)
			}
		case tar.TypeLink:
			if err = removeNonDir(root, name); err == nil {
				err = root.Link(filepath.FromSlash(path.Clean(hdr.Linkname)), name)
			}
		default:
			continue
		}
		if err != nil {
			return count, fmt.Errorf("extract %q: %w", hdr.Name, err)
		}
		count++
	}
}

// writeRootFile replaces name with the content of r. An existing symlink is
// removed first, so the write never lands in its target.
func writeRootFile(root *os.Root, name string, r io.Reader, perm fs.FileMode) error {
	if st, err := root.Lstat(name); err == nil && !st.Mode().IsRegular() {
		if err := removeNonDir(root, name); err != nil {
			return err
		}
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func removeNonDir(root *os.Root, name string) error {
	st, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if st.IsDir() {
		return fmt.Errorf("a directory with this name exists")
	}
	return root.Remove(name)
}

// parseLsLine splits one `ls -l` line. The name is taken verbatim after the
// eighth column: collapsing its spaces, or cutting a regular file name at
// " -> ", would make a later delete hit a different file.
func parseLsLine(line string) (fields []string, name string, ok bool) {
	rest := line
	columns := 8
	for len(fields) < columns {
		rest = strings.TrimLeft(rest, " \t")
		i := strings.IndexAny(rest, " \t")
		if i <= 0 {
			return nil, "", false
		}
		fields = append(fields, rest[:i])
		rest = rest[i:]
		// Devices show "major, minor" where other files show a size.
		if len(fields) == 5 && strings.HasSuffix(fields[4], ",") {
			columns = 9
		}
	}
	if columns == 9 {
		fields = append(fields[:5], fields[6:]...)
	}
	name = rest[1:]
	if strings.HasPrefix(fields[0], "l") {
		name, _, _ = strings.Cut(name, " -> ")
	}
	return fields, name, name != ""
}
