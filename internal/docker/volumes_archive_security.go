// volumes_archive_security.go — pre-flight validation of volume backup
// archives before the helper container extracts them.
//
// The restore helper runs `tar xzf … -C /data` inside an ephemeral container,
// which stops classic ".." traversal from reaching the host. A crafted
// archive can still plant a symlink (e.g. p -> /backup) and write THROUGH it
// into whatever that container has mounted — including the host directory
// bound at /backup. Validating every header here, before extraction, closes
// that vector: absolute paths, ".." components, and links resolving outside
// the volume root are rejected with one actionable error.

package docker

import (
	"archive/tar"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// volumeRoot mirrors the helper's mount point; every archive entry must stay
// inside it once resolved.
const volumeRoot = "/data"

// Archive limits. Tests lower the entry limit to stay fast.
var maxArchiveEntries = 500_000

const maxArchiveBytes = int64(1) << 37

// validateVolumeArchive streams path through gzip+tar and rejects any entry
// whose name or link target could escape volumeRoot. Hard limits (entry count
// and decompressed bytes) also cap decompression-bomb DoS.
func validateVolumeArchive(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open archive: %w", err)
	}
	defer closeWithLog(f)

	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("not a gzip archive: %w", err)
	}
	defer closeWithLog(gz)

	tr := tar.NewReader(gz)
	entries, total := 0, int64(0)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read archive: %w", err)
		}
		entries++
		total += hdr.Size
		if entries > maxArchiveEntries {
			return fmt.Errorf("archive has more than %d entries", maxArchiveEntries)
		}
		if total > maxArchiveBytes {
			return fmt.Errorf("archive exceeds %d GiB uncompressed", maxArchiveBytes>>30)
		}
		if err := checkEntry(hdr); err != nil {
			return err
		}
	}
}

// checkEntry rejects traversal names and links escaping volumeRoot.
func checkEntry(hdr *tar.Header) error {
	reject := func(what string) error {
		return fmt.Errorf("archive entry %q escapes the volume", what)
	}
	name := filepath.ToSlash(hdr.Name)
	// Anchor-free rejection first: absolute paths and explicit ".." elements
	// are never legitimate volume members. Only after this gate do we join
	// onto volumeRoot, so nothing can climb out during normalization.
	if name == "" || path.IsAbs(name) || hasDotDotElem(name) {
		return reject(hdr.Name)
	}
	target := path.Join(volumeRoot, path.Clean(name))
	if !withinVolumeRoot(target) {
		return reject(hdr.Name)
	}

	switch hdr.Typeflag {
	case tar.TypeSymlink:
		if resolveWithin(path.Dir(target), filepath.ToSlash(hdr.Linkname)) == "" {
			return fmt.Errorf("symlink %q -> %q escapes the volume", hdr.Name, hdr.Linkname)
		}
	case tar.TypeLink:
		link := filepath.ToSlash(hdr.Linkname)
		if path.IsAbs(link) || hasDotDotElem(link) {
			return fmt.Errorf("hardlink %q -> %q escapes the volume", hdr.Name, hdr.Linkname)
		}
	}
	return nil
}

func hasDotDotElem(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func withinVolumeRoot(p string) bool {
	return p == volumeRoot || strings.HasPrefix(p, volumeRoot+"/")
}

// resolveWithin joins base (already inside volumeRoot) with a possibly
// relative link target and returns the resolved path if it stays inside
// volumeRoot, else "". Absolute targets must themselves be inside volumeRoot.
func resolveWithin(base, link string) string {
	var resolved string
	if path.IsAbs(link) {
		resolved = path.Clean(link)
	} else {
		resolved = path.Join(base, link)
	}
	if withinVolumeRoot(resolved) {
		return resolved
	}
	return ""
}
