package restic

import (
	"fmt"
	"path"
	"strings"
	"testing"
)

func TestValidBrowsePath(t *testing.T) {
	tests := []struct {
		value string
		valid bool
	}{
		{value: "/", valid: true},
		{value: "/etc", valid: true},
		{value: "/var/lib/open-go-panel", valid: true},
		{value: "", valid: false},
		{value: "relative", valid: false},
		{value: "/etc/../shadow", valid: false},
		{value: "/etc//shadow", valid: false},
		{value: "/etc\nshadow", valid: false},
		{value: "/etc\x00shadow", valid: false},
	}
	for _, test := range tests {
		t.Run(fmt.Sprintf("%q", test.value), func(t *testing.T) {
			if got := validBrowsePath(test.value); got != test.valid {
				t.Fatalf("validBrowsePath(%q) = %t, want %t", test.value, got, test.valid)
			}
		})
	}
}

func TestSnapshotListArgsAlwaysScopeDirectory(t *testing.T) {
	id := strings.Repeat("a", 64)
	tests := []struct {
		name      string
		directory string
		query     string
		want      []string
	}{
		{
			name:      "root",
			directory: "/",
			want:      []string{"ls", "--json", id, "/"},
		},
		{
			name:      "nested directory",
			directory: "/var/www",
			want:      []string{"ls", "--json", id, "/var/www"},
		},
		{
			name:      "recursive search stays in current directory",
			directory: "/var/www",
			query:     "index",
			want:      []string{"ls", "--json", "--recursive", id, "/var/www"},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := snapshotListArgs(id, test.directory, test.query)
			if strings.Join(got, " ") != strings.Join(test.want, " ") {
				t.Fatalf("snapshotListArgs() = %#v, want %#v", got, test.want)
			}
		})
	}
}

func TestAppendSnapshotEntryFiltersDirectoryAndAppliesOffset(t *testing.T) {
	page := SnapshotPage{Entries: []SnapshotEntry{}}
	seen := 0
	entries := []SnapshotEntry{
		{Path: "/var/www"},
		{Path: "/var/www/site"},
		{Path: "/var/www/app"},
		{Path: "/var/www/site/index.html"},
		{Path: "/var/log/app.log"},
	}
	for _, entry := range entries {
		if err := appendSnapshotEntry(&page, entry, "/var/www", "", &seen, 1); err != nil {
			t.Fatal(err)
		}
	}
	if len(page.Entries) != 1 || page.Entries[0].Path != "/var/www/app" {
		t.Fatalf("unexpected page after filtering and offset: %#v", page)
	}
}

func TestAppendSnapshotEntryStopsAfterPageLimit(t *testing.T) {
	page := SnapshotPage{Entries: []SnapshotEntry{}}
	seen := 0
	for i := 0; i < 251; i++ {
		entry := SnapshotEntry{Path: path.Join("/", fmt.Sprintf("file-%03d", i))}
		err := appendSnapshotEntry(&page, entry, "/", "", &seen, 0)
		if i < 250 && err != nil {
			t.Fatalf("entry %d returned unexpected error: %v", i, err)
		}
		if i == 250 && err != errStopJSONScan {
			t.Fatalf("entry 251 error = %v, want page-stop sentinel", err)
		}
	}
	if len(page.Entries) != 250 {
		t.Fatalf("entry count = %d, want 250", len(page.Entries))
	}
	if !page.More {
		t.Fatal("More = false, want true when an additional entry exists")
	}
}

func TestAppendSnapshotEntrySearchIsCaseInsensitive(t *testing.T) {
	page := SnapshotPage{Entries: []SnapshotEntry{}}
	seen := 0
	entry := SnapshotEntry{Path: "/var/www/Site/Index.HTML"}
	if err := appendSnapshotEntry(&page, entry, "/var/www", "site/index", &seen, 0); err != nil {
		t.Fatal(err)
	}
	if len(page.Entries) != 1 || page.Entries[0].Path != entry.Path {
		t.Fatalf("search did not return matching entry: %#v", page.Entries)
	}
}
