package downloader

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"rimetail/internal/config"
)

const (
	StageDownloading = "downloading"
	StageExtracting  = "extracting"
)

type Progress struct {
	Stage      string
	Downloaded int64
	Total      int64
}

type ProgressFunc func(Progress)

type Result struct {
	Dir        string
	ArchiveURL string
	Branch     string
	Bytes      int64
	Cleanup    func()
}

type Downloader struct {
	Client *http.Client
}

func New() *Downloader {
	return &Downloader{
		Client: &http.Client{
			Timeout: 15 * time.Minute,
		},
	}
}

func (d *Downloader) DownloadModel(ctx context.Context, model config.LanguageModel, onProgress ProgressFunc) (*Result, error) {
	rawURL := strings.TrimSpace(model.DownloadURL)
	if rawURL == "" {
		return nil, errors.New("language model download URL is empty")
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, fmt.Errorf("parse language model URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("language model URL must include a host")
	}

	filename := model.TargetFilename()
	if err := config.ValidateModelFilename(filename); err != nil {
		return nil, err
	}

	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}

	tempRoot, err := os.MkdirTemp("", "rimetail-model-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	cleanup := func() {
		_ = os.RemoveAll(tempRoot)
	}

	destPath := filepath.Join(tempRoot, filename)
	written, _, err := downloadFile(ctx, client, rawURL, destPath, onProgress)
	if err != nil {
		cleanup()
		return nil, err
	}

	if strings.HasSuffix(strings.ToLower(filename), ".zip") {
		if onProgress != nil {
			onProgress(Progress{
				Stage:      StageExtracting,
				Downloaded: written,
				Total:      written,
			})
		}
		extractDir := filepath.Join(tempRoot, "extracted")
		if err := extractZip(destPath, extractDir); err != nil {
			cleanup()
			return nil, fmt.Errorf("extract archive: %w", err)
		}
		modelRoot, err := resolveExtractedRoot(extractDir)
		if err != nil {
			cleanup()
			return nil, err
		}
		return &Result{
			Dir:        modelRoot,
			ArchiveURL: rawURL,
			Bytes:      written,
			Cleanup:    cleanup,
		}, nil
	}

	return &Result{
		Dir:        tempRoot,
		ArchiveURL: rawURL,
		Bytes:      written,
		Cleanup:    cleanup,
	}, nil
}

func (d *Downloader) Download(ctx context.Context, repo config.Repo, onProgress ProgressFunc) (*Result, error) {
	candidates, err := archiveCandidates(repo)
	if err != nil {
		return nil, err
	}

	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}

	tempRoot, err := os.MkdirTemp("", "rimetail-dl-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	cleanup := func() {
		_ = os.RemoveAll(tempRoot)
	}

	zipPath := filepath.Join(tempRoot, "scheme.zip")
	var (
		usedURL    string
		usedBranch string
		written    int64
		lastErr    error
	)

	for _, cand := range candidates {
		n, status, err := downloadFile(ctx, client, cand.url, zipPath, onProgress)
		if err == nil {
			usedURL = cand.url
			usedBranch = cand.branch
			written = n
			lastErr = nil
			break
		}
		lastErr = err
		if status != http.StatusNotFound {
			break
		}
	}

	if lastErr != nil {
		cleanup()
		return nil, lastErr
	}

	if onProgress != nil {
		onProgress(Progress{
			Stage:      StageExtracting,
			Downloaded: written,
			Total:      written,
		})
	}

	extractDir := filepath.Join(tempRoot, "extracted")
	if err := extractZip(zipPath, extractDir); err != nil {
		cleanup()
		return nil, fmt.Errorf("extract archive: %w", err)
	}

	schemeRoot, err := resolveExtractedRoot(extractDir)
	if err != nil {
		cleanup()
		return nil, err
	}

	return &Result{
		Dir:        schemeRoot,
		ArchiveURL: usedURL,
		Branch:     usedBranch,
		Bytes:      written,
		Cleanup:    cleanup,
	}, nil
}

type archiveCandidate struct {
	url    string
	branch string
}

// ArchiveURLs resolves candidate zip download URLs for a repository.
func ArchiveURLs(repo config.Repo) ([]string, error) {
	candidates, err := archiveCandidates(repo)
	if err != nil {
		return nil, err
	}
	urls := make([]string, len(candidates))
	for i, c := range candidates {
		urls[i] = c.url
	}
	return urls, nil
}

func archiveCandidates(repo config.Repo) ([]archiveCandidate, error) {
	raw := strings.TrimSpace(repo.URL)
	if raw == "" {
		return nil, errors.New("repository URL is empty")
	}

	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("parse repository URL: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return nil, fmt.Errorf("unsupported URL scheme %q", u.Scheme)
	}
	if u.Host == "" {
		return nil, errors.New("repository URL must include a host")
	}

	if strings.HasSuffix(strings.ToLower(u.Path), ".zip") {
		return []archiveCandidate{{url: raw, branch: strings.TrimSpace(repo.Branch)}}, nil
	}

	branches := candidateBranches(repo)
	cleanPath := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
	host := strings.ToLower(u.Host)
	base := fmt.Sprintf("%s://%s%s", u.Scheme, u.Host, cleanPath)

	candidates := make([]archiveCandidate, 0, len(branches))
	for _, branch := range branches {
		escapedBranch := escapeBranchPath(branch)
		var archiveURL string
		switch {
		case strings.Contains(host, "gitlab"):
			repoName := path.Base(cleanPath)
			archiveURL = fmt.Sprintf("%s/-/archive/%s/%s-%s.zip", base, escapedBranch, repoName, url.PathEscape(branch))
		case strings.Contains(host, "gitee"):
			archiveURL = fmt.Sprintf("%s/repository/archive/%s.zip", base, escapedBranch)
		default:
			archiveURL = fmt.Sprintf("%s/archive/refs/heads/%s.zip", base, escapedBranch)
		}
		candidates = append(candidates, archiveCandidate{
			url:    archiveURL,
			branch: branch,
		})
	}
	return candidates, nil
}

func candidateBranches(repo config.Repo) []string {
	if b := strings.TrimSpace(repo.Branch); b != "" {
		return []string{b}
	}
	return []string{"main", "master"}
}

func escapeBranchPath(branch string) string {
	parts := strings.Split(branch, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func downloadFile(ctx context.Context, client *http.Client, rawURL, destPath string, onProgress ProgressFunc) (int64, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("User-Agent", "rimetail")

	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, fmt.Errorf("download %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, resp.StatusCode, fmt.Errorf("download %s: unexpected HTTP %d", rawURL, resp.StatusCode)
	}

	f, err := os.Create(destPath)
	if err != nil {
		return 0, resp.StatusCode, fmt.Errorf("create temp archive: %w", err)
	}

	var reader io.Reader = resp.Body
	if onProgress != nil {
		reader = &progressReader{
			r:          resp.Body,
			total:      resp.ContentLength,
			onProgress: onProgress,
		}
	}

	n, copyErr := io.Copy(f, reader)
	closeErr := f.Close()
	if copyErr != nil {
		return n, resp.StatusCode, fmt.Errorf("write archive: %w", copyErr)
	}
	if closeErr != nil {
		return n, resp.StatusCode, fmt.Errorf("close archive: %w", closeErr)
	}
	return n, resp.StatusCode, nil
}

type progressReader struct {
	r          io.Reader
	downloaded int64
	total      int64
	onProgress ProgressFunc
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.downloaded += int64(n)
		p.onProgress(Progress{
			Stage:      StageDownloading,
			Downloaded: p.downloaded,
			Total:      p.total,
		})
	}
	return n, err
}

func extractZip(zipPath, destDir string) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer zr.Close()

	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	cleanDest := filepath.Clean(destDir)

	for _, f := range zr.File {
		if f.Mode()&os.ModeSymlink != 0 {
			continue
		}

		targetPath := filepath.Join(cleanDest, filepath.FromSlash(f.Name))
		rel, err := filepath.Rel(cleanDest, targetPath)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
			return fmt.Errorf("illegal archive entry path: %s", f.Name)
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(targetPath, 0o755); err != nil {
				return err
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(targetPath), 0o755); err != nil {
			return err
		}

		if err := extractZipFile(f, targetPath); err != nil {
			return err
		}
	}
	return nil
}

func extractZipFile(f *zip.File, targetPath string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()

	mode := f.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}

	out, err := os.OpenFile(targetPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(out, rc)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

// resolveExtractedRoot unwraps the single top-level directory created by GitHub/GitLab zip archives.
func resolveExtractedRoot(extractDir string) (string, error) {
	entries, err := os.ReadDir(extractDir)
	if err != nil {
		return "", fmt.Errorf("read extracted dir: %w", err)
	}

	var visible []os.DirEntry
	for _, e := range entries {
		if e.Name() == "__MACOSX" {
			continue
		}
		visible = append(visible, e)
	}

	if len(visible) == 1 && visible[0].IsDir() {
		return filepath.Join(extractDir, visible[0].Name()), nil
	}
	return extractDir, nil
}
