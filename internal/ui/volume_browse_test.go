package ui

import "dockerman/internal/domain"

import "dockerman/internal/docker"

import "testing"

// sampleLsLong mimics `ls -laL` output for a volume directory. With -L,
// symlinks are dereferenced so a symlink to a directory shows a "d" prefix and
// a symlink to a file shows a "-" prefix; neither carries a " -> target" arrow.
const sampleLsLong = `total 8
drwxr-xr-x    1 root     root           48 Aug 22 06:00 .
drwxrwxrwt    1 root     root         4498 Aug 22 11:58 ..
-rw-rw-r--    1 nikolya  nikolya          0 Aug 22 06:00 file.txt
drwxr-xr-x    1 nikolya  nikolya         24 Aug 22 06:00 realdir
drwxr-xr-x    1 nikolya  nikolya          0 Aug 22 06:00 symdir
-rw-rw-r--    1 nikolya  nikolya      1234 Aug 22 06:00 symfile
drwxr-xr-x    1 nikolya  nikolya          0 Aug 22 06:00 my dir
`

func findItem(items []domain.FileItem, name string) (domain.FileItem, bool) {
	for _, it := range items {
		if it.Name == name {
			return it, true
		}
	}
	return domain.FileItem{}, false
}

func TestParseLsLongOutput_DirAndFile(t *testing.T) {
	items := docker.ParseLsLongOutput(sampleLsLong, true) // withParent -> ".." added

	if it, ok := findItem(items, ".."); !ok || !it.IsDir {
		t.Fatalf("expected navigable \"..\" entry first; got %v", items[0])
	}
	if items[0].Name != ".." {
		t.Errorf("\"..\" must be pinned to the top, got %q", items[0].Name)
	}

	if it, ok := findItem(items, "realdir"); !ok || !it.IsDir {
		t.Errorf("realdir should be detected as a directory")
	}
	if it, ok := findItem(items, "file.txt"); !ok || it.IsDir {
		t.Errorf("file.txt should NOT be a directory")
	}
	if it, ok := findItem(items, "symdir"); !ok || !it.IsDir {
		t.Errorf("symlink-to-dir (ls -laL) must be navigable as a directory")
	}
	if it, ok := findItem(items, "symfile"); !ok || it.IsDir {
		t.Errorf("symlink-to-file must stay a file (IsDir=false)")
	}
	if it, ok := findItem(items, "my dir"); !ok || !it.IsDir {
		t.Errorf("directory name with spaces must parse as a directory")
	}

	// A literal ".." coming from ls itself must not be duplicated.
	count := 0
	for _, it := range items {
		if it.Name == ".." {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected exactly one \"..\" entry, got %d", count)
	}
}

func TestParseLsLongOutput_RootHasNoParent(t *testing.T) {
	items := docker.ParseLsLongOutput(sampleLsLong, false) // root -> no ".."
	for _, it := range items {
		if it.Name == ".." {
			t.Errorf("root listing must not contain \"..\"")
		}
	}
}

func TestVolumeBrowseNextSub(t *testing.T) {
	cases := []struct {
		cur   string
		name  string
		isDir bool
		want  string
		desc  bool
	}{
		{"", "a", true, "a", true},
		{"a", "b", true, "a/b", true},
		{"a/b", "c", true, "a/b/c", true},
		{"a/b", "..", true, "a", true},
		{"a", "..", true, "", true},
		{"", "..", true, "", true},
		{"a", "file.txt", false, "", false},
	}
	for _, c := range cases {
		got, desc := volumeBrowseNextSub(c.cur, c.name, c.isDir)
		if got != c.want || desc != c.desc {
			t.Errorf("volumeBrowseNextSub(%q,%q,%v) = (%q,%v); want (%q,%v)",
				c.cur, c.name, c.isDir, got, desc, c.want, c.desc)
		}
	}
}
