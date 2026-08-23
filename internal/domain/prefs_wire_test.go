package domain

import (
	"encoding/json"
	"strings"
	"testing"
)

// These keys are the persisted prefs.json contract. The struct tags match
// Go's default field names on purpose; this test locks them so an accidental
// rename cannot silently orphan every user's preferences file.
func TestPrefsWireKeysAreStable(t *testing.T) {
	sp, _ := json.Marshal(SortPrefs{})
	for _, key := range []string{"Containers", "Images", "Networks", "Volumes", "Compose", "Processes"} {
		if !strings.Contains(string(sp), `"`+key+`":`) {
			t.Errorf("SortPrefs lost wire key %q: %s", key, sp)
		}
	}

	ss, _ := json.Marshal(SortState{Column: 2, Asc: true})
	for _, key := range []string{"column", "asc"} {
		if !strings.Contains(string(ss), `"`+key+`":`) {
			t.Errorf("SortState lost wire key %q: %s", key, ss)
		}
	}

	tc, _ := json.Marshal(ThresholdsConfig{DiskUsagePct: 1})
	for _, key := range []string{"DiskUsagePct", "MemUsagePct", "DockerStoragePct", "BuildCacheBytes"} {
		if !strings.Contains(string(tc), `"`+key+`":`) {
			t.Errorf("ThresholdsConfig lost wire key %q: %s", key, tc)
		}
	}
}
