package docker

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

type archiveEntry struct {
	name, link, body string
	typ              byte
}

// buildArchive gzips the given tar entries into a temp file.
func buildArchive(t *testing.T, dir string, entries []archiveEntry) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		hdr := &tar.Header{Name: e.name, Typeflag: e.typ, Linkname: e.link}
		if e.typ == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typ == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "backup.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestValidateVolumeArchive(t *testing.T) {
	dir := t.TempDir()

	cases := []struct {
		name    string
		entries []archiveEntry
		wantErr bool
	}{
		{"benign files", []archiveEntry{
			{name: "app.conf", typ: tar.TypeReg, body: "ok"},
			{name: "sub/data.txt", typ: tar.TypeReg, body: "x"},
		}, false},
		{"internal symlink ok", []archiveEntry{
			{name: "latest", typ: tar.TypeSymlink, link: "v1"},
		}, false},
		{"dotdot name rejected", []archiveEntry{
			{name: "../evil.txt", typ: tar.TypeReg},
		}, true},
		{"absolute name rejected", []archiveEntry{
			{name: "/etc/passwd", typ: tar.TypeReg},
		}, true},
		{"symlink to backup mount rejected", []archiveEntry{
			{name: "p", typ: tar.TypeSymlink, link: "/backup"},
		}, true},
		{"symlink dotdot escape rejected", []archiveEntry{
			{name: "d/p", typ: tar.TypeSymlink, link: "../../../etc"},
		}, true},
		{"hardlink outside rejected", []archiveEntry{
			{name: "h", typ: tar.TypeLink, link: "/data/../../host"},
		}, true},
		{"nested traversal normalizes out", []archiveEntry{
			{name: "a/b/../../../c", typ: tar.TypeReg},
		}, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := buildArchive(t, dir, tc.entries)
			err := validateVolumeArchive(p)
			if tc.wantErr && err == nil {
				t.Error("expected rejection")
			}
			if !tc.wantErr && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}

	// Not-a-gzip must fail cleanly.
	bad := filepath.Join(dir, "bad.tar.gz")
	if err := os.WriteFile(bad, []byte("definitely not gzip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := validateVolumeArchive(bad); err == nil {
		t.Error("non-gzip archive must be rejected")
	}
}
