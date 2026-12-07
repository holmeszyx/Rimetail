package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	appDirName     = "rimetail"
	configFileName = "config.json"

	DeployKindRepo  = "repo"
	DeployKindModel = "model"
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

type DeploymentRecord struct {
	Kind          string    `json:"kind"`
	Name          string    `json:"name"`
	URL           string    `json:"url"`
	Branch        string    `json:"branch,omitempty"`
	TargetDir     string    `json:"target_dir"`
	ArchiveURL    string    `json:"archive_url,omitempty"`
	DeployedAt    time.Time `json:"deployed_at"`
	FilesDeployed int       `json:"files_deployed,omitempty"`
	BackupDir     string    `json:"backup_dir,omitempty"`
}

type Config struct {
	CustomRepos         []Repo             `json:"custom_repos"`
	CustomModels        []LanguageModel    `json:"custom_models,omitempty"`
	HiddenBuiltinRepos  []string           `json:"hidden_builtin_repos,omitempty"`
	HiddenBuiltinModels []string           `json:"hidden_builtin_models,omitempty"`
	RimeDataDir         string             `json:"rime_data_dir,omitempty"`
	Deployments         []DeploymentRecord `json:"deployments,omitempty"`
}

type RemoveResult struct {
	HiddenBuiltin    bool
	RestoredBuiltins bool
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
	for _, b := range builtins {
		if isHiddenName(cfg.HiddenBuiltinRepos, b.Name) {
			continue
		}
		all = append(all, b)
	}
	for _, r := range cfg.CustomRepos {
		r.Builtin = false
		all = append(all, r)
	}
	if len(all) == 0 {
		return builtins
	}
	return all
}

func AllLanguageModels(cfg Config) []LanguageModel {
	builtins := BuiltinLanguageModels()
	all := make([]LanguageModel, 0, len(builtins)+len(cfg.CustomModels))
	for _, b := range builtins {
		if isHiddenName(cfg.HiddenBuiltinModels, b.Name) {
			continue
		}
		all = append(all, b)
	}
	for _, m := range cfg.CustomModels {
		m.Builtin = false
		all = append(all, m)
	}
	if len(all) == 0 {
		return builtins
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
	existingRepos := make([]Repo, 0, len(BuiltinRepos())+len(cfg.CustomRepos))
	existingRepos = append(existingRepos, BuiltinRepos()...)
	existingRepos = append(existingRepos, cfg.CustomRepos...)
	for _, existing := range existingRepos {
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

func RemoveRepo(cfg *Config, name string) (RemoveResult, error) {
	var res RemoveResult
	found := false

	for _, b := range BuiltinRepos() {
		if strings.EqualFold(b.Name, name) {
			if !isHiddenName(cfg.HiddenBuiltinRepos, b.Name) {
				cfg.HiddenBuiltinRepos = append(cfg.HiddenBuiltinRepos, b.Name)
			}
			res.HiddenBuiltin = true
			found = true
			break
		}
	}

	if !found {
		for i, r := range cfg.CustomRepos {
			if strings.EqualFold(r.Name, name) {
				cfg.CustomRepos = append(cfg.CustomRepos[:i], cfg.CustomRepos[i+1:]...)
				found = true
				break
			}
		}
	}

	if !found {
		return RemoveResult{}, fmt.Errorf("repository %q not found", name)
	}

	if countVisibleRepos(*cfg) == 0 {
		cfg.HiddenBuiltinRepos = nil
		res.RestoredBuiltins = true
	}
	return res, nil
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
	existingModels := make([]LanguageModel, 0, len(BuiltinLanguageModels())+len(cfg.CustomModels))
	existingModels = append(existingModels, BuiltinLanguageModels()...)
	existingModels = append(existingModels, cfg.CustomModels...)
	for _, existing := range existingModels {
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

func RemoveLanguageModel(cfg *Config, name string) (RemoveResult, error) {
	var res RemoveResult
	found := false

	for _, b := range BuiltinLanguageModels() {
		if strings.EqualFold(b.Name, name) {
			if !isHiddenName(cfg.HiddenBuiltinModels, b.Name) {
				cfg.HiddenBuiltinModels = append(cfg.HiddenBuiltinModels, b.Name)
			}
			res.HiddenBuiltin = true
			found = true
			break
		}
	}

	if !found {
		for i, m := range cfg.CustomModels {
			if strings.EqualFold(m.Name, name) {
				cfg.CustomModels = append(cfg.CustomModels[:i], cfg.CustomModels[i+1:]...)
				found = true
				break
			}
		}
	}

	if !found {
		return RemoveResult{}, fmt.Errorf("language model %q not found", name)
	}

	if countVisibleModels(*cfg) == 0 {
		cfg.HiddenBuiltinModels = nil
		res.RestoredBuiltins = true
	}
	return res, nil
}

func isHiddenName(hidden []string, name string) bool {
	for _, h := range hidden {
		if strings.EqualFold(strings.TrimSpace(h), name) {
			return true
		}
	}
	return false
}

func countVisibleRepos(cfg Config) int {
	count := len(cfg.CustomRepos)
	for _, b := range BuiltinRepos() {
		if !isHiddenName(cfg.HiddenBuiltinRepos, b.Name) {
			count++
		}
	}
	return count
}

func countVisibleModels(cfg Config) int {
	count := len(cfg.CustomModels)
	for _, b := range BuiltinLanguageModels() {
		if !isHiddenName(cfg.HiddenBuiltinModels, b.Name) {
			count++
		}
	}
	return count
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

func RecordDeployment(cfg *Config, rec DeploymentRecord) {
	rec.Kind = strings.TrimSpace(rec.Kind)
	rec.Name = strings.TrimSpace(rec.Name)
	rec.URL = strings.TrimSpace(rec.URL)
	rec.Branch = strings.TrimSpace(rec.Branch)
	rec.TargetDir = strings.TrimSpace(rec.TargetDir)
	rec.ArchiveURL = strings.TrimSpace(rec.ArchiveURL)
	rec.BackupDir = strings.TrimSpace(rec.BackupDir)
	if rec.DeployedAt.IsZero() {
		rec.DeployedAt = time.Now()
	}

	normURL := normalizeRecordURL(rec.Kind, rec.URL)
	normTarget := normalizeTargetDir(rec.TargetDir)

	for i, existing := range cfg.Deployments {
		if existing.Kind == rec.Kind &&
			normalizeRecordURL(existing.Kind, existing.URL) == normURL &&
			normalizeTargetDir(existing.TargetDir) == normTarget {
			cfg.Deployments[i] = rec
			return
		}
	}
	cfg.Deployments = append(cfg.Deployments, rec)
}

func LastRepoDeployment(cfg Config, repo Repo, targetDir string) *DeploymentRecord {
	normTarget := normalizeTargetDir(targetDir)
	normURL := normalizeURL(repo.URL)
	if normTarget == "" || normURL == "" {
		return nil
	}
	wantBranch := strings.TrimSpace(repo.Branch)

	var best *DeploymentRecord
	for i := range cfg.Deployments {
		rec := cfg.Deployments[i]
		if rec.Kind != DeployKindRepo {
			continue
		}
		if normalizeURL(rec.URL) != normURL {
			continue
		}
		if normalizeTargetDir(rec.TargetDir) != normTarget {
			continue
		}
		recBranch := strings.TrimSpace(rec.Branch)
		if wantBranch != "" && recBranch != "" && recBranch != wantBranch {
			continue
		}
		if best == nil || rec.DeployedAt.After(best.DeployedAt) {
			cp := rec
			best = &cp
		}
	}
	return best
}

func LastModelDeployment(cfg Config, model LanguageModel, targetDir string) *DeploymentRecord {
	normTarget := normalizeTargetDir(targetDir)
	normURL := normalizeDownloadURL(model.DownloadURL)
	if normTarget == "" || normURL == "" {
		return nil
	}

	var best *DeploymentRecord
	for i := range cfg.Deployments {
		rec := cfg.Deployments[i]
		if rec.Kind != DeployKindModel {
			continue
		}
		if normalizeDownloadURL(rec.URL) != normURL {
			continue
		}
		if normalizeTargetDir(rec.TargetDir) != normTarget {
			continue
		}
		if best == nil || rec.DeployedAt.After(best.DeployedAt) {
			cp := rec
			best = &cp
		}
	}
	return best
}

func normalizeRecordURL(kind, raw string) string {
	if kind == DeployKindModel {
		return normalizeDownloadURL(raw)
	}
	return normalizeURL(raw)
}

func normalizeTargetDir(dir string) string {
	return normalizeTargetDirForOS(dir, runtime.GOOS)
}

func normalizeTargetDirForOS(dir, goos string) string {
	s := strings.TrimSpace(dir)
	if s == "" {
		return ""
	}
	cleaned := filepath.Clean(s)
	if goos == "windows" {
		return strings.ToLower(cleaned)
	}
	return cleaned
}
