package config

import (
	"path/filepath"
	"testing"
	"time"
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

	// Hide builtin while a custom repo exists.
	res, err := RemoveRepo(&cfg, "oh-my-rime")
	if err != nil {
		t.Fatalf("RemoveRepo(builtin) failed: %v", err)
	}
	if !res.HiddenBuiltin || res.RestoredBuiltins {
		t.Fatalf("RemoveRepo(builtin) = %+v, want HiddenBuiltin=true RestoredBuiltins=false", res)
	}
	if all := AllRepos(cfg); len(all) != 1 || all[0].Name != "custom1" {
		t.Fatalf("AllRepos after hiding builtin = %+v, want only custom1", all)
	}

	// Duplicate builtin check still applies while builtin is hidden.
	if err := AddCustomRepo(&cfg, Repo{Name: "oh-my-rime", URL: "https://github.com/other/repo"}); err == nil {
		t.Fatal("expected duplicate error for hidden builtin repo name")
	}

	// Removing the last remaining repo in the category restores all builtins.
	res, err = RemoveRepo(&cfg, "custom1")
	if err != nil {
		t.Fatalf("RemoveRepo(custom1) failed: %v", err)
	}
	if res.HiddenBuiltin || !res.RestoredBuiltins {
		t.Fatalf("RemoveRepo(custom1) = %+v, want HiddenBuiltin=false RestoredBuiltins=true", res)
	}
	if len(cfg.CustomRepos) != 0 || len(cfg.HiddenBuiltinRepos) != 0 {
		t.Fatalf("expected empty custom/hidden repos after restore, got custom=%d hidden=%v", len(cfg.CustomRepos), cfg.HiddenBuiltinRepos)
	}
	if all := AllRepos(cfg); len(all) != len(BuiltinRepos()) || !all[0].Builtin {
		t.Fatalf("expected builtin repos to reappear, got %+v", all)
	}

	// Hiding the only remaining builtin repo immediately restores all builtins.
	res, err = RemoveRepo(&cfg, "oh-my-rime")
	if err != nil {
		t.Fatalf("RemoveRepo(only builtin) failed: %v", err)
	}
	if !res.HiddenBuiltin || !res.RestoredBuiltins {
		t.Fatalf("RemoveRepo(only builtin) = %+v, want HiddenBuiltin=true RestoredBuiltins=true", res)
	}
	if len(cfg.HiddenBuiltinRepos) != 0 {
		t.Fatalf("expected HiddenBuiltinRepos cleared, got %v", cfg.HiddenBuiltinRepos)
	}

	// Manually hidden config with no custom repos still exposes builtins.
	if all := AllRepos(Config{HiddenBuiltinRepos: []string{"oh-my-rime"}}); len(all) != len(BuiltinRepos()) {
		t.Fatalf("expected AllRepos fallback to builtins when all hidden, got %+v", all)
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

	// Hide builtin language model while custom model exists and verify persistence.
	res, err := RemoveLanguageModel(&loaded, "wanxiang-lts-zh-hans")
	if err != nil {
		t.Fatalf("RemoveLanguageModel(builtin) failed: %v", err)
	}
	if !res.HiddenBuiltin || res.RestoredBuiltins {
		t.Fatalf("RemoveLanguageModel(builtin) = %+v, want HiddenBuiltin=true RestoredBuiltins=false", res)
	}
	if err := store.Save(loaded); err != nil {
		t.Fatalf("Save hidden builtin model failed: %v", err)
	}
	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Reload failed: %v", err)
	}
	if all := AllLanguageModels(reloaded); len(all) != 1 || all[0].Name != "custom-gram" {
		t.Fatalf("AllLanguageModels after hide = %+v, want only custom-gram", all)
	}

	// Deleting the last custom model restores hidden builtin models.
	res, err = RemoveLanguageModel(&reloaded, "custom-gram")
	if err != nil {
		t.Fatalf("RemoveLanguageModel(custom) failed: %v", err)
	}
	if res.HiddenBuiltin || !res.RestoredBuiltins {
		t.Fatalf("RemoveLanguageModel(custom) = %+v, want HiddenBuiltin=false RestoredBuiltins=true", res)
	}
	if len(reloaded.CustomModels) != 0 || len(reloaded.HiddenBuiltinModels) != 0 {
		t.Fatalf("expected 0 custom/hidden models after restore, got custom=%d hidden=%v", len(reloaded.CustomModels), reloaded.HiddenBuiltinModels)
	}
	if all := AllLanguageModels(reloaded); len(all) != len(BuiltinLanguageModels()) || !all[0].Builtin {
		t.Fatalf("expected builtin language models to reappear, got %+v", all)
	}

	// Hiding the only remaining builtin model immediately restores builtins.
	res, err = RemoveLanguageModel(&reloaded, "wanxiang-lts-zh-hans")
	if err != nil {
		t.Fatalf("RemoveLanguageModel(only builtin) failed: %v", err)
	}
	if !res.HiddenBuiltin || !res.RestoredBuiltins {
		t.Fatalf("RemoveLanguageModel(only builtin) = %+v, want HiddenBuiltin=true RestoredBuiltins=true", res)
	}
}

func TestDeploymentRecordsSaveLoadAndMatch(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(filepath.Join(dir, "config.json"))
	targetA := filepath.Join(dir, "RimeA")
	targetB := filepath.Join(dir, "RimeB")

	t1 := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 12, 5, 14, 30, 0, 0, time.UTC)
	t3 := time.Date(2026, 12, 6, 8, 15, 0, 0, time.UTC)

	var cfg Config
	RecordDeployment(&cfg, DeploymentRecord{
		Kind:          DeployKindRepo,
		Name:          "oh-my-rime",
		URL:           "https://github.com/Mintimate/oh-my-rime",
		Branch:        "main",
		TargetDir:     targetA,
		ArchiveURL:    "https://github.com/Mintimate/oh-my-rime/archive/refs/heads/main.zip",
		DeployedAt:    t1,
		FilesDeployed: 10,
	})
	// Re-deploying the same repo to the same target updates the record in place.
	RecordDeployment(&cfg, DeploymentRecord{
		Kind:          DeployKindRepo,
		Name:          "oh-my-rime",
		URL:           "https://github.com/Mintimate/oh-my-rime.git",
		Branch:        "main",
		TargetDir:     targetA,
		ArchiveURL:    "https://github.com/Mintimate/oh-my-rime/archive/refs/heads/main.zip",
		DeployedAt:    t2,
		FilesDeployed: 42,
		BackupDir:     targetA + ".backup-20261205-143000",
	})
	// Deploying a language model preserves the scheme repo record.
	RecordDeployment(&cfg, DeploymentRecord{
		Kind:          DeployKindModel,
		Name:          "wanxiang-lts-zh-hans",
		URL:           "https://github.com/amzxyz/rime-wanxiang-data/releases/download/LTS/wanxiang-lts-zh-hans.gram",
		TargetDir:     targetA,
		DeployedAt:    t3,
		FilesDeployed: 1,
	})

	if len(cfg.Deployments) != 2 {
		t.Fatalf("expected 2 deployment records (updated in place), got %d", len(cfg.Deployments))
	}

	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save failed: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load failed: %v", err)
	}

	repoTests := []struct {
		name      string
		repo      Repo
		targetDir string
		wantMatch bool
	}{
		{
			name:      "exact builtin match",
			repo:      BuiltinRepos()[0],
			targetDir: targetA,
			wantMatch: true,
		},
		{
			name:      "auto branch matches recorded branch",
			repo:      Repo{Name: "oh-my-rime", URL: "https://github.com/Mintimate/oh-my-rime/"},
			targetDir: targetA,
			wantMatch: true,
		},
		{
			name:      "different branch does not match",
			repo:      Repo{Name: "oh-my-rime", URL: "https://github.com/Mintimate/oh-my-rime", Branch: "dev"},
			targetDir: targetA,
			wantMatch: false,
		},
		{
			name:      "different target dir does not match",
			repo:      BuiltinRepos()[0],
			targetDir: targetB,
			wantMatch: false,
		},
		{
			name:      "different repo does not match",
			repo:      Repo{Name: "rime-ice", URL: "https://github.com/iDvel/rime-ice", Branch: "main"},
			targetDir: targetA,
			wantMatch: false,
		},
	}

	for _, tc := range repoTests {
		t.Run(tc.name, func(t *testing.T) {
			got := LastRepoDeployment(loaded, tc.repo, tc.targetDir)
			if (got != nil) != tc.wantMatch {
				t.Fatalf("LastRepoDeployment() = %+v, wantMatch %v", got, tc.wantMatch)
			}
			if tc.wantMatch {
				if !got.DeployedAt.Equal(t2) {
					t.Fatalf("DeployedAt = %v, want %v", got.DeployedAt, t2)
				}
				if got.FilesDeployed != 42 {
					t.Fatalf("FilesDeployed = %d, want 42", got.FilesDeployed)
				}
			}
		})
	}

	modelMatch := LastModelDeployment(loaded, BuiltinLanguageModels()[0], targetA)
	if modelMatch == nil || !modelMatch.DeployedAt.Equal(t3) {
		t.Fatalf("LastModelDeployment() = %+v, want DeployedAt=%v", modelMatch, t3)
	}
	if other := LastModelDeployment(loaded, BuiltinLanguageModels()[0], targetB); other != nil {
		t.Fatalf("expected nil model deployment for other target dir, got %+v", other)
	}

	if normalizeTargetDirForOS(`C:\Users\Alice\Rime\`, "windows") != normalizeTargetDirForOS(`c:\users\alice\rime`, "windows") {
		t.Fatal("expected Windows target dir normalization to be case-insensitive")
	}
	if normalizeTargetDirForOS(`/Home/Rime`, "linux") == normalizeTargetDirForOS(`/home/rime`, "linux") {
		t.Fatal("expected Linux target dir normalization to preserve case")
	}
}
