package rime

import "testing"

func TestIsUserCustomPath(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: "default.custom.yaml", want: true},
		{path: "weasel.custom.yaml", want: true},
		{path: "squirrel.custom.yaml", want: true},
		{path: "rime_mint.custom.yaml", want: true},
		{path: "sub/foo.custom.yml", want: true},
		{path: "installation.yaml", want: true},
		{path: "user.yaml", want: true},
		{path: "custom_phrase.txt", want: true},
		{path: "rime_mint.userdb/000001.ldb", want: true},
		{path: "build/default.yaml", want: true},
		{path: "sync/device-1/default.custom.yaml", want: true},
		{path: "default.yaml", want: false},
		{path: "weasel.yaml", want: false},
		{path: "rime_mint.schema.yaml", want: false},
		{path: "dicts/rime_mint.dict.yaml", want: false},
		{path: "lua/aux_code/flypy.lua", want: false},
		{path: "opencc/emoji.json", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			if got := IsUserCustomPath(tc.path); got != tc.want {
				t.Fatalf("IsUserCustomPath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}

func TestIsRepoMetadataPath(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: ".git/HEAD", want: true},
		{path: ".github/workflows/ci.yml", want: true},
		{path: ".gitignore", want: true},
		{path: "README.md", want: true},
		{path: "README_zh-CHT.md", want: true},
		{path: "LICENSE", want: true},
		{path: "dicts/.DS_Store", want: true},
		{path: "default.yaml", want: false},
		{path: "dicts/README.md", want: false},
		{path: "lua/script.lua", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.path, func(t *testing.T) {
			if got := IsRepoMetadataPath(tc.path); got != tc.want {
				t.Fatalf("IsRepoMetadataPath(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}
