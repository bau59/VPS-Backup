package appservice

import (
	"testing"

	"github.com/bau59/vps-backup/internal/restic"
)

func TestSnapshotMatchesTaskSources(t *testing.T) {
	tests := []struct {
		name        string
		paths       []string
		sourcePaths []string
		want        bool
	}{
		{
			name:        "native directory snapshot",
			paths:       []string{"/home/bau/apps/site"},
			sourcePaths: []string{"/home/bau/apps/site"},
			want:        true,
		},
		{
			name:        "native system glob snapshot",
			paths:       []string{"/etc/php/8.3/fpm/conf.d/ioncube.ini"},
			sourcePaths: []string{"/etc/php/*/fpm/conf.d/*.ini"},
			want:        true,
		},
		{
			name:        "legacy TAR snapshot is not a parent",
			paths:       []string{"items/item-id/payload.tar"},
			sourcePaths: []string{"/home/bau/apps/site"},
			want:        false,
		},
		{
			name:        "full server root",
			paths:       []string{"/"},
			sourcePaths: []string{"/"},
			want:        true,
		},
	}

	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			snapshot := restic.Snapshot{Paths: testCase.paths}
			if got := snapshotMatchesTaskSources(snapshot, testCase.sourcePaths); got != testCase.want {
				t.Fatalf("snapshotMatchesTaskSources() = %t, want %t", got, testCase.want)
			}
		})
	}
}
