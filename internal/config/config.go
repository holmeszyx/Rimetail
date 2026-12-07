package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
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

type LanguageModel struct {
	Name        string `json:"name"`
	SourceURL   string `json:"source_url,omitempty"`
	DownloadURL string `json:"download_url"`
	Filename    string `json:"filename,omitempty"`
	Builtin     bool   `json:"-"`
}

func (m LanguageModel) TargetFilename() string {
	if name := strings.TrimSpace(m.Filename); name != "" {
		return name
	}
	u, err := url.Parse(strings.TrimSpace(m.DownloadURL))
	if err != nil {
		return ""
	}
	base := path.Base(u.Path)
	if base == "" || base == "." || base == "/" {
		return ""
	}
	if unescaped, err := url.PathUnescape(base); err == nil {
		base = unescaped
	}
	return strings.TrimSpace(base)
}

type Config struct {
	CustomRepos  []Repo          `json:"custom_repos"`
	CustomModels []LanguageModel `json:"custom_models,omitempty"`
	RimeDataDir  string          `json:"rime_data_dir,omitempty"`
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

func BuiltinLanguageModels() []LanguageModel {
	return []LanguageModel{
		{
			Name:        "wanxiang-lts-zh-hans",
			SourceURL:   "https://github.com/amzxyz/rime-wanxiang-data/releases#release-LTS",
			DownloadURL: "https://github.com/amzxyz/rime-wanxiang-data/releases/download/LTS/wanxiang-lts-zh-hans.gram",
			Filename:    "wanxiang-lts-zh-hans.gram",
			Builtin:     true,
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
	for i := range cfg.CustomModels {
		cfg.CustomModels[i].Builtin = false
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

func AllLanguageModels(cfg Config) []LanguageModel {
	builtins := BuiltinLanguageModels()
	all := make([]LanguageModel, 0, len(builtins)+len(cfg.CustomModels))
	all = append(all, builtins...)
	for _, m := range cfg.CustomModels {
		m.Builtin = false
		all = append(all, m)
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
	if err := validateHTTPURL(repo.URL, "repository URL"); err != nil {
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

func AddCustomLanguageModel(cfg *Config, model LanguageModel) error {
	model.Name = strings.TrimSpace(model.Name)
	model.SourceURL = strings.TrimSpace(model.SourceURL)
	model.DownloadURL = strings.TrimSpace(model.DownloadURL)
	model.Filename = strings.TrimSpace(model.Filename)
	model.Builtin = false

	if model.Name == "" {
		return errors.New("language model name is required")
	}
	if err := validateHTTPURL(model.DownloadURL, "download URL"); err != nil {
		return err
	}
	if model.SourceURL != "" {
		if err := validateHTTPURL(model.SourceURL, "source URL"); err != nil {
			return err
		}
	}

	filename := model.TargetFilename()
	if err := ValidateModelFilename(filename); err != nil {
		return err
	}

	normURL := normalizeDownloadURL(model.DownloadURL)
	for _, existing := range AllLanguageModels(*cfg) {
		if strings.EqualFold(existing.Name, model.Name) {
			return fmt.Errorf("language model %q already exists", model.Name)
		}
		if normalizeDownloadURL(existing.DownloadURL) == normURL {
			return fmt.Errorf("language model download URL %q already exists", model.DownloadURL)
		}
	}

	cfg.CustomModels = append(cfg.CustomModels, model)
	return nil
}

func RemoveCustomLanguageModel(cfg *Config, name string) error {
	for _, b := range BuiltinLanguageModels() {
		if strings.EqualFold(b.Name, name) {
			return fmt.Errorf("cannot remove builtin language model %q", b.Name)
		}
	}

	for i, m := range cfg.CustomModels {
		if strings.EqualFold(m.Name, name) {
			cfg.CustomModels = append(cfg.CustomModels[:i], cfg.CustomModels[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("language model %q not found", name)
}

func ValidateModelFilename(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("language model filename could not be determined from URL; specify a filename")
	}
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid language model filename %q", name)
	}
	return nil
}

func validateHTTPURL(raw, field string) error {
	if raw == "" {
		return fmt.Errorf("%s is required", field)
	}
	u, err := url.Parse(raw)
	if err != nil {
		return fmt.Errorf("invalid %s: %w", field, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%s must use http or https", field)
	}
	if u.Host == "" {
		return fmt.Errorf("%s must include a host", field)
	}
	return nil
}

func normalizeURL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "/")
	s = strings.TrimSuffix(s, ".git")
	return strings.ToLower(s)
}

func normalizeDownloadURL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, "/")
	return strings.ToLower(s)
}
