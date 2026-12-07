package config

import (
	"path/filepath"
	"testing"
)

func TestStoreLoadSave(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "rimetail", "config.json"))

	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load missing file returned error: %v", err)
	}
	if len(cfg.CustomRepos) != 0 {
		t.Fatalf("expected 0 custom repos, got %d", len(cfg.CustomRepos))
	}

	if err := AddCustomRepo(&cfg, Repo{
		Name:   "rime-ice",
		URL:    "https://github.com/iDvel/rime-ice",
		Branch: "main",
	}); err != nil {
		t.Fatalf("AddCustomRepo failed: %v", err)
	}
	cfg.RimeDataDir = filepath.Join(dir, "Rime")

	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load after Save failed: %v", err)
	}
	if loaded.RimeDataDir != cfg.RimeDataDir {
		t.Fatalf("RimeDataDir = %q, want %q", loaded.RimeDataDir, cfg.RimeDataDir)
	}
	if len(loaded.CustomRepos) != 1 || loaded.CustomRepos[0].Name != "rime-ice" {
		t.Fatalf("unexpected custom repos: %+v", loaded.CustomRepos)
	}
	if loaded.CustomRepos[0].Builtin {
		t.Fatalf("custom repo should not be marked builtin")
	}
}

func TestAllReposIncludesBuiltin(t *testing.T) {
	all := AllRepos(Config{})
	if len(all) == 0 {
		t.Fatal("expected at least one builtin repo")
	}
	if all[0].URL != "https://github.com/Mintimate/oh-my-rime" {
		t.Fatalf("builtin repo URL = %q, want oh-my-rime", all[0].URL)
	}
	if !all[0].Builtin {
		t.Fatal("expected first repo to be builtin")
	}
}

func TestAddAndRemoveCustomRepo(t *testing.T) {
	tests := []struct {
		name    string
		repo    Repo
		wantErr bool
	}{
		{
			name:    "valid github repo",
			repo:    Repo{Name: "rime-ice", URL: "https://github.com/iDvel/rime-ice"},
			wantErr: false,
		},
		{
			name:    "empty name",
			repo:    Repo{Name: "", URL: "https://github.com/foo/bar"},
			wantErr: true,
		},
		{
			name:    "invalid scheme",
			repo:    Repo{Name: "ssh-repo", URL: "git@github.com:foo/bar.git"},
			wantErr: true,
		},
		{
			name:    "duplicate builtin name",
			repo:    Repo{Name: "oh-my-rime", URL: "https://github.com/other/repo"},
			wantErr: true,
		},
		{
			name:    "duplicate builtin url with .git",
			repo:    Repo{Name: "dup-url", URL: "https://github.com/Mintimate/oh-my-rime.git"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var cfg Config
			err := AddCustomRepo(&cfg, tc.repo)
			if (err != nil) != tc.wantErr {
				t.Fatalf("AddCustomRepo() err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}

	var cfg Config
	if err := AddCustomRepo(&cfg, Repo{Name: "custom1", URL: "https://github.com/a/b"}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := RemoveCustomRepo(&cfg, "oh-my-rime"); err == nil {
		t.Fatal("expected error when removing builtin repo")
	}
	if err := RemoveCustomRepo(&cfg, "custom1"); err != nil {
		t.Fatalf("RemoveCustomRepo failed: %v", err)
	}
	if len(cfg.CustomRepos) != 0 {
		t.Fatalf("expected 0 custom repos after removal, got %d", len(cfg.CustomRepos))
	}
}
