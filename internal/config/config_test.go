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

func TestAllLanguageModelsIncludesBuiltin(t *testing.T) {
	all := AllLanguageModels(Config{})
	if len(all) == 0 {
		t.Fatal("expected at least one builtin language model")
	}
	got := all[0]
	if !got.Builtin {
		t.Fatal("expected first language model to be builtin")
	}
	if got.SourceURL != "https://github.com/amzxyz/rime-wanxiang-data/releases#release-LTS" {
		t.Fatalf("builtin SourceURL = %q", got.SourceURL)
	}
	if got.DownloadURL != "https://github.com/amzxyz/rime-wanxiang-data/releases/download/LTS/wanxiang-lts-zh-hans.gram" {
		t.Fatalf("builtin DownloadURL = %q", got.DownloadURL)
	}
	if got.TargetFilename() != "wanxiang-lts-zh-hans.gram" {
		t.Fatalf("builtin TargetFilename() = %q, want wanxiang-lts-zh-hans.gram", got.TargetFilename())
	}
}

func TestAddAndRemoveCustomLanguageModel(t *testing.T) {
	tests := []struct {
		name    string
		model   LanguageModel
		wantErr bool
	}{
		{
			name: "valid gram url auto filename",
			model: LanguageModel{
				Name:        "wanxiang-pro",
				DownloadURL: "https://example.com/models/wanxiang-pro.gram",
			},
			wantErr: false,
		},
		{
			name: "valid custom filename override",
			model: LanguageModel{
				Name:        "custom-model",
				SourceURL:   "https://example.com/releases",
				DownloadURL: "https://example.com/download?id=123",
				Filename:    "custom.gram",
			},
			wantErr: false,
		},
		{
			name: "empty name",
			model: LanguageModel{
				Name:        "",
				DownloadURL: "https://example.com/model.gram",
			},
			wantErr: true,
		},
		{
			name: "invalid download scheme",
			model: LanguageModel{
				Name:        "ftp-model",
				DownloadURL: "ftp://example.com/model.gram",
			},
			wantErr: true,
		},
		{
			name: "invalid source url",
			model: LanguageModel{
				Name:        "bad-source",
				SourceURL:   "not-a-url",
				DownloadURL: "https://example.com/model.gram",
			},
			wantErr: true,
		},
		{
			name: "missing filename on root url",
			model: LanguageModel{
				Name:        "no-file",
				DownloadURL: "https://example.com/",
			},
			wantErr: true,
		},
		{
			name: "path traversal filename",
			model: LanguageModel{
				Name:        "evil",
				DownloadURL: "https://example.com/model.gram",
				Filename:    "../evil.gram",
			},
			wantErr: true,
		},
		{
			name: "duplicate builtin name",
			model: LanguageModel{
				Name:        "wanxiang-lts-zh-hans",
				DownloadURL: "https://example.com/other.gram",
			},
			wantErr: true,
		},
		{
			name: "duplicate builtin download url",
			model: LanguageModel{
				Name:        "dup-url",
				DownloadURL: "https://github.com/amzxyz/rime-wanxiang-data/releases/download/LTS/wanxiang-lts-zh-hans.gram",
			},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var cfg Config
			err := AddCustomLanguageModel(&cfg, tc.model)
			if (err != nil) != tc.wantErr {
				t.Fatalf("AddCustomLanguageModel() err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}

	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "config.json"))
	var cfg Config
	if err := AddCustomLanguageModel(&cfg, LanguageModel{
		Name:        "custom-gram",
		DownloadURL: "https://example.com/custom.gram",
	}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}
	if len(loaded.CustomModels) != 1 || loaded.CustomModels[0].Name != "custom-gram" || loaded.CustomModels[0].Builtin {
		t.Fatalf("unexpected loaded custom models: %+v", loaded.CustomModels)
	}

	if err := RemoveCustomLanguageModel(&loaded, "wanxiang-lts-zh-hans"); err == nil {
		t.Fatal("expected error when removing builtin language model")
	}
	if err := RemoveCustomLanguageModel(&loaded, "custom-gram"); err != nil {
		t.Fatalf("RemoveCustomLanguageModel failed: %v", err)
	}
	if len(loaded.CustomModels) != 0 {
		t.Fatalf("expected 0 custom models after removal, got %d", len(loaded.CustomModels))
	}
}
