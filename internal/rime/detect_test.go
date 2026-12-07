package rime

import (
	"path/filepath"
	"testing"
)

func TestDetectDataDir(t *testing.T) {
	tests := []struct {
		name     string
		goos     string
		env      map[string]string
		home     string
		existing map[string]bool
		want     string
		wantErr  bool
	}{
		{
			name: "windows uses APPDATA",
			goos: "windows",
			env:  map[string]string{"APPDATA": `C:\Users\alice\AppData\Roaming`},
			home: `C:\Users\alice`,
			want: filepath.Join(`C:\Users\alice\AppData\Roaming`, "Rime"),
		},
		{
			name: "windows fallback when APPDATA empty",
			goos: "windows",
			env:  map[string]string{},
			home: `C:\Users\alice`,
			want: filepath.Join(`C:\Users\alice`, "AppData", "Roaming", "Rime"),
		},
		{
			name: "darwin squirrel path",
			goos: "darwin",
			env:  map[string]string{},
			home: "/Users/alice",
			want: filepath.Join("/Users/alice", "Library", "Rime"),
		},
		{
			name: "linux picks existing ibus dir",
			goos: "linux",
			env:  map[string]string{},
			home: "/home/alice",
			existing: map[string]bool{
				filepath.Join("/home/alice", ".config", "ibus", "rime"): true,
			},
			want: filepath.Join("/home/alice", ".config", "ibus", "rime"),
		},
		{
			name: "linux defaults to fcitx5 when none exist",
			goos: "linux",
			env:  map[string]string{},
			home: "/home/alice",
			want: filepath.Join("/home/alice", ".local", "share", "fcitx5", "rime"),
		},
		{
			name:    "unsupported os",
			goos:    "plan9",
			env:     map[string]string{},
			home:    "/usr/alice",
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := detectDataDir(
				tc.goos,
				func(k string) string { return tc.env[k] },
				tc.home,
				func(p string) bool { return tc.existing[p] },
			)
			if (err != nil) != tc.wantErr {
				t.Fatalf("detectDataDir() err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("detectDataDir() = %q, want %q", got, tc.want)
			}
		})
	}
}
