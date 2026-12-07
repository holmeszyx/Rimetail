package downloader

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rimetail/internal/config"
)

const maxMetadataResponseBytes = 2 << 20

type UpdateInfo struct {
	UpdatedAt time.Time
	Branch    string
	CommitSHA string
}

func (d *Downloader) CheckRepoUpdate(ctx context.Context, repo config.Repo) (*UpdateInfo, error) {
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

	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}

	if strings.HasSuffix(strings.ToLower(u.Path), ".zip") {
		info, _, err := checkHTTPHead(ctx, client, raw, strings.TrimSpace(repo.Branch))
		return info, err
	}

	cleanPath := strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), ".git")
	host := strings.ToLower(u.Host)
	branches := candidateBranches(repo)

	switch {
	case host == "github.com" || host == "www.github.com":
		owner, repoName, ok := splitOwnerRepo(cleanPath)
		if !ok {
			return nil, fmt.Errorf("invalid GitHub repository path %q", cleanPath)
		}
		return checkGitHubRepo(ctx, client, owner, repoName, branches)

	case strings.Contains(host, "gitlab"):
		projectPath := strings.TrimPrefix(cleanPath, "/")
		if projectPath == "" {
			return nil, fmt.Errorf("invalid GitLab repository path %q", cleanPath)
		}
		return checkGitLabRepo(ctx, client, u.Scheme, u.Host, projectPath, branches)

	case strings.Contains(host, "gitee"):
		owner, repoName, ok := splitOwnerRepo(cleanPath)
		if !ok {
			return nil, fmt.Errorf("invalid Gitee repository path %q", cleanPath)
		}
		return checkGiteeRepo(ctx, client, u.Scheme, u.Host, owner, repoName, branches)

	default:
		candidates, err := archiveCandidates(repo)
		if err != nil {
			return nil, err
		}
		var lastErr error
		for _, cand := range candidates {
			info, status, err := checkHTTPHead(ctx, client, cand.url, cand.branch)
			if err == nil {
				return info, nil
			}
			lastErr = err
			if status != http.StatusNotFound {
				break
			}
		}
		return nil, lastErr
	}
}

func (d *Downloader) CheckModelUpdate(ctx context.Context, model config.LanguageModel) (*UpdateInfo, error) {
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

	client := d.Client
	if client == nil {
		client = http.DefaultClient
	}

	if owner, repoName, tag, asset, ok := parseGitHubReleaseAssetURL(u); ok {
		info, status, err := checkGitHubReleaseAsset(ctx, client, owner, repoName, tag, asset)
		if err == nil {
			return info, nil
		}
		if status != http.StatusForbidden && status != http.StatusTooManyRequests {
			return nil, err
		}
	}

	info, _, err := checkHTTPHead(ctx, client, rawURL, "")
	return info, err
}

func checkGitHubRepo(ctx context.Context, client *http.Client, owner, repoName string, branches []string) (*UpdateInfo, error) {
	var lastErr error
	for _, branch := range branches {
		apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/commits/%s",
			url.PathEscape(owner), url.PathEscape(repoName), escapeBranchPath(branch))
		body, status, err := doMetadataGET(ctx, client, apiURL, "application/vnd.github+json")
		if err == nil {
			info, parseErr := parseGitHubCommitJSON(body, branch)
			if parseErr != nil {
				return nil, parseErr
			}
			return info, nil
		}

		if status == http.StatusForbidden || status == http.StatusTooManyRequests {
			atomInfo, atomStatus, atomErr := checkGitHubAtom(ctx, client, owner, repoName, branch)
			if atomErr == nil {
				return atomInfo, nil
			}
			lastErr = atomErr
			if atomStatus == http.StatusNotFound {
				continue
			}
			break
		}

		lastErr = err
		if status != http.StatusNotFound && status != http.StatusUnprocessableEntity {
			break
		}
	}
	return nil, lastErr
}

func parseGitHubCommitJSON(data []byte, branch string) (*UpdateInfo, error) {
	var resp struct {
		SHA    string `json:"sha"`
		Commit struct {
			Committer struct {
				Date string `json:"date"`
			} `json:"committer"`
			Author struct {
				Date string `json:"date"`
			} `json:"author"`
		} `json:"commit"`
	}
	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parse GitHub commit response: %w", err)
	}
	rawDate := strings.TrimSpace(resp.Commit.Committer.Date)
	if rawDate == "" {
		rawDate = strings.TrimSpace(resp.Commit.Author.Date)
	}
	updatedAt, err := parseISOTime(rawDate)
	if err != nil {
		return nil, fmt.Errorf("parse GitHub commit date: %w", err)
	}
	return &UpdateInfo{
		UpdatedAt: updatedAt,
		Branch:    branch,
		CommitSHA: strings.TrimSpace(resp.SHA),
	}, nil
}

func checkGitHubAtom(ctx context.Context, client *http.Client, owner, repoName, branch string) (*UpdateInfo, int, error) {
	atomURL := fmt.Sprintf("https://github.com/%s/%s/commits/%s.atom",
		url.PathEscape(owner), url.PathEscape(repoName), escapeBranchPath(branch))
	body, status, err := doMetadataGET(ctx, client, atomURL, "application/atom+xml")
	if err != nil {
		return nil, status, err
	}

	var feed struct {
		Updated string `xml:"updated"`
		Entries []struct {
			ID      string `xml:"id"`
			Updated string `xml:"updated"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(body, &feed); err != nil {
		return nil, status, fmt.Errorf("parse GitHub atom feed: %w", err)
	}

	rawDate := strings.TrimSpace(feed.Updated)
	sha := ""
	if len(feed.Entries) > 0 {
		if entryDate := strings.TrimSpace(feed.Entries[0].Updated); entryDate != "" {
			rawDate = entryDate
		}
		if _, after, ok := strings.Cut(feed.Entries[0].ID, "Commit/"); ok {
			sha = strings.TrimSpace(after)
		}
	}

	updatedAt, err := parseISOTime(rawDate)
	if err != nil {
		return nil, status, fmt.Errorf("parse GitHub atom date: %w", err)
	}
	return &UpdateInfo{
		UpdatedAt: updatedAt,
		Branch:    branch,
		CommitSHA: sha,
	}, status, nil
}

func checkGitLabRepo(ctx context.Context, client *http.Client, scheme, host, projectPath string, branches []string) (*UpdateInfo, error) {
	var lastErr error
	for _, branch := range branches {
		apiURL := fmt.Sprintf("%s://%s/api/v4/projects/%s/repository/commits/%s",
			scheme, host, url.PathEscape(projectPath), url.PathEscape(branch))
		body, status, err := doMetadataGET(ctx, client, apiURL, "application/json")
		if err == nil {
			var resp struct {
				ID            string `json:"id"`
				CommittedDate string `json:"committed_date"`
				CreatedAt     string `json:"created_at"`
			}
			if err := json.Unmarshal(body, &resp); err != nil {
				return nil, fmt.Errorf("parse GitLab commit response: %w", err)
			}
			rawDate := strings.TrimSpace(resp.CommittedDate)
			if rawDate == "" {
				rawDate = strings.TrimSpace(resp.CreatedAt)
			}
			updatedAt, err := parseISOTime(rawDate)
			if err != nil {
				return nil, fmt.Errorf("parse GitLab commit date: %w", err)
			}
			return &UpdateInfo{
				UpdatedAt: updatedAt,
				Branch:    branch,
				CommitSHA: strings.TrimSpace(resp.ID),
			}, nil
		}

		lastErr = err
		if status != http.StatusNotFound {
			break
		}
	}
	return nil, lastErr
}

func checkGiteeRepo(ctx context.Context, client *http.Client, scheme, host, owner, repoName string, branches []string) (*UpdateInfo, error) {
	var lastErr error
	for _, branch := range branches {
		apiURL := fmt.Sprintf("%s://%s/api/v5/repos/%s/%s/commits/%s",
			scheme, host, url.PathEscape(owner), url.PathEscape(repoName), url.PathEscape(branch))
		body, status, err := doMetadataGET(ctx, client, apiURL, "application/json")
		if err == nil {
			info, parseErr := parseGitHubCommitJSON(body, branch)
			if parseErr != nil {
				return nil, fmt.Errorf("parse Gitee commit response: %w", parseErr)
			}
			return info, nil
		}

		lastErr = err
		if status != http.StatusNotFound {
			break
		}
	}
	return nil, lastErr
}

func checkGitHubReleaseAsset(ctx context.Context, client *http.Client, owner, repoName, tag, assetName string) (*UpdateInfo, int, error) {
	apiURL := fmt.Sprintf("https://api.github.com/repos/%s/%s/releases/tags/%s",
		url.PathEscape(owner), url.PathEscape(repoName), url.PathEscape(tag))
	body, status, err := doMetadataGET(ctx, client, apiURL, "application/vnd.github+json")
	if err != nil {
		return nil, status, err
	}

	var resp struct {
		PublishedAt string `json:"published_at"`
		CreatedAt   string `json:"created_at"`
		Assets      []struct {
			Name      string `json:"name"`
			UpdatedAt string `json:"updated_at"`
			CreatedAt string `json:"created_at"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, status, fmt.Errorf("parse GitHub release response: %w", err)
	}

	rawDate := ""
	for _, a := range resp.Assets {
		if a.Name == assetName {
			rawDate = strings.TrimSpace(a.UpdatedAt)
			if rawDate == "" {
				rawDate = strings.TrimSpace(a.CreatedAt)
			}
			break
		}
	}
	if rawDate == "" {
		rawDate = strings.TrimSpace(resp.PublishedAt)
	}
	if rawDate == "" {
		rawDate = strings.TrimSpace(resp.CreatedAt)
	}
	updatedAt, err := parseISOTime(rawDate)
	if err != nil {
		return nil, status, fmt.Errorf("parse GitHub release date: %w", err)
	}
	return &UpdateInfo{
		UpdatedAt: updatedAt,
	}, status, nil
}

func checkHTTPHead(ctx context.Context, client *http.Client, rawURL, branch string) (*UpdateInfo, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("User-Agent", "rimetail")

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("check %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("check %s: unexpected HTTP %d", rawURL, resp.StatusCode)
	}

	lastMod := strings.TrimSpace(resp.Header.Get("Last-Modified"))
	if lastMod == "" {
		return nil, resp.StatusCode, errors.New("remote server did not provide a Last-Modified header")
	}
	updatedAt, err := http.ParseTime(lastMod)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("parse Last-Modified %q: %w", lastMod, err)
	}
	return &UpdateInfo{
		UpdatedAt: updatedAt,
		Branch:    branch,
	}, resp.StatusCode, nil
}

func doMetadataGET(ctx context.Context, client *http.Client, rawURL, accept string) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("User-Agent", "rimetail")
	if accept != "" {
		req.Header.Set("Accept", accept)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("check %s: %w", rawURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, resp.StatusCode, fmt.Errorf("check %s: unexpected HTTP %d", rawURL, resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxMetadataResponseBytes))
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response %s: %w", rawURL, err)
	}
	return body, resp.StatusCode, nil
}

func splitOwnerRepo(cleanPath string) (string, string, bool) {
	trimmed := strings.Trim(cleanPath, "/")
	parts := strings.Split(trimmed, "/")
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func parseGitHubReleaseAssetURL(u *url.URL) (owner, repo, tag, asset string, ok bool) {
	host := strings.ToLower(u.Host)
	if host != "github.com" && host != "www.github.com" {
		return "", "", "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 6 || parts[2] != "releases" || parts[3] != "download" {
		return "", "", "", "", false
	}
	assetName := parts[5]
	if unescaped, err := url.PathUnescape(assetName); err == nil {
		assetName = unescaped
	}
	tagName := parts[4]
	if unescaped, err := url.PathUnescape(tagName); err == nil {
		tagName = unescaped
	}
	return parts[0], parts[1], tagName, assetName, true
}

func parseISOTime(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, errors.New("empty timestamp")
	}
	if t, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339, raw)
}
