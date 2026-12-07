package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	appDirName     = "rimetail"
	configFileName = "config.json"
)

type Repo struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Branch  string `json:"branch,omitempty"`
	Builtin bool   `json:"-"`
}

type Config struct {
	CustomRepos []Repo `json:"custom_repos"`
	RimeDataDir string `json:"rime_data_dir,omitempty"`
}

type Store struct {
	path string
}

func BuiltinRepos() []Repo {
	return []Repo{
		{
			Name:    "oh-my-rime",
			URL:     "https://github.com/Mintimate/oh-my-rime",
			Branch:  "main",
			Builtin: true,
		},
	}
}

func DefaultStore() (*Store, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return nil, fmt.Errorf("resolve user config dir: %w", err)
	}
	return NewStore(filepath.Join(base, appDirName, configFileName)), nil
}

func NewStore(path string) *Store {
	return &Store{path: path}
}

func (s *Store) Load() (Config, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Config{}, nil
		}
		return Config{}, fmt.Errorf("read config %s: %w", s.path, err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config %s: %w", s.path, err)
	}
	for i := range cfg.CustomRepos {
		cfg.CustomRepos[i].Builtin = false
	}
	return cfg, nil
}

func (s *Store) Save(cfg Config) error {
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create config dir %s: %w", dir, err)
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal config: %w", err)
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config in %s: %w", dir, err)
	}
	tmpPath := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return fmt.Errorf("write temp config %s: %w", tmpPath, err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp config %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace config %s: %w", s.path, err)
	}
	return nil
}

func AllRepos(cfg Config) []Repo {
	builtins := BuiltinRepos()
	all := make([]Repo, 0, len(builtins)+len(cfg.CustomRepos))
	all = append(all, builtins...)
	for _, r := range cfg.CustomRepos {
		r.Builtin = false
		all = append(all, r)
	}
	return all
}

func AddCustomRepo(cfg *Config, repo Repo) error {
	repo.Name = strings.TrimSpace(repo.Name)
	repo.URL = strings.TrimSpace(repo.URL)
	repo.Branch = strings.TrimSpace(repo.Branch)
	repo.Builtin = false

	if repo.Name == "" {
		return errors.New("repository name is required")
	}
	if err := validateRepoURL(repo.URL); err != nil {
		return err
	}

	normURL := normalizeURL(repo.URL)
	for _, existing := range AllRepos(*cfg) {
		if strings.EqualFold(existing.Name, repo.Name) {
			return fmt.Errorf("repository %q already exists", repo.Name)
		}
		if normalizeURL(existing.URL) == normURL {
			return fmt.Errorf("repository URL %q already exists", repo.URL)
		}
	}

	cfg.CustomRepos = append(cfg.CustomRepos, repo)
	return nil
}

func RemoveCustomRepo(cfg *Config, name string) error {
	for _, b := range BuiltinRepos() {
		if strings.EqualFold(b.Name, name) {
			return fmt.Errorf("cannot remove builtin repository %q", b.Name)
		}
	}

	for i, r := range cfg.CustomRepos {
		if strings.EqualFold(r.Name, name) {
			cfg.CustomRepos = append(cfg.CustomRepos[:i], cfg.CustomRepos[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("repository %q not found", name)
}

func validateRepoURL(raw string) error {
	if raw == "" {
		return errors.New("repository URL is required")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid repository URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("repository URL must use http or https")
	}
	if u.Host == "" {
		return errors.New("repository URL must include a host")
	}
	return nil
}

func normalizeURL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	return strings.ToLower(s)
}
