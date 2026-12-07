package downloader

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
	"time"

	"rimetail/internal/config"
)

func TestCheckRepoUpdate(t *testing.T) {
	wantTime := time.Date(2026, 12, 5, 14, 20, 30, 0, time.UTC)

	tests := []struct {
		name       string
		repo       config.Repo
		handler    func(*http.Request) (*http.Response, error)
		wantBranch string
		wantSHA    string
		wantTime   time.Time
		wantErr    bool
	}{
		{
			name: "github explicit branch api",
			repo: config.Repo{
				Name:   "oh-my-rime",
				URL:    "https://github.com/Mintimate/oh-my-rime",
				Branch: "main",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != "https://api.github.com/repos/Mintimate/oh-my-rime/commits/main" {
					t.Fatalf("unexpected URL: %s", r.URL.String())
				}
				return jsonResp(http.StatusOK, `{"sha":"abcdef1234567890","commit":{"committer":{"date":"2026-12-05T14:20:30Z"}}}`), nil
			},
			wantBranch: "main",
			wantSHA:    "abcdef1234567890",
			wantTime:   wantTime,
		},
		{
			name: "github branch fallback main to master",
			repo: config.Repo{
				Name: "legacy",
				URL:  "https://github.com/owner/legacy.git",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				switch r.URL.String() {
				case "https://api.github.com/repos/owner/legacy/commits/main":
					return jsonResp(http.StatusNotFound, `{}`), nil
				case "https://api.github.com/repos/owner/legacy/commits/master":
					return jsonResp(http.StatusOK, `{"sha":"1234567","commit":{"author":{"date":"2026-12-05T14:20:30Z"}}}`), nil
				default:
					t.Fatalf("unexpected URL: %s", r.URL.String())
					return nil, nil
				}
			},
			wantBranch: "master",
			wantSHA:    "1234567",
			wantTime:   wantTime,
		},
		{
			name: "github api rate limited falls back to atom feed",
			repo: config.Repo{
				Name:   "oh-my-rime",
				URL:    "https://github.com/Mintimate/oh-my-rime",
				Branch: "main",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				switch r.URL.String() {
				case "https://api.github.com/repos/Mintimate/oh-my-rime/commits/main":
					return jsonResp(http.StatusForbidden, `{"message":"API rate limit exceeded"}`), nil
				case "https://github.com/Mintimate/oh-my-rime/commits/main.atom":
					atom := `<?xml version="1.0" encoding="UTF-8"?>
<feed xmlns="http://www.w3.org/2005/Atom">
  <updated>2026-12-05T14:20:30Z</updated>
  <entry>
    <id>tag:github.com,2008:Grit::Commit/9876543210abcdef</id>
    <updated>2026-12-05T14:20:30Z</updated>
  </entry>
</feed>`
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(bytes.NewBufferString(atom)),
						Header:     http.Header{"Content-Type": []string{"application/atom+xml"}},
					}, nil
				default:
					t.Fatalf("unexpected URL: %s", r.URL.String())
					return nil, nil
				}
			},
			wantBranch: "main",
			wantSHA:    "9876543210abcdef",
			wantTime:   wantTime,
		},
		{
			name: "gitlab commit api",
			repo: config.Repo{
				Name:   "gl-pack",
				URL:    "https://gitlab.com/team/sub/rime-pack",
				Branch: "main",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				want := "https://gitlab.com/api/v4/projects/team%2Fsub%2Frime-pack/repository/commits/main"
				if r.URL.String() != want {
					t.Fatalf("URL = %q, want %q", r.URL.String(), want)
				}
				return jsonResp(http.StatusOK, `{"id":"deadbeef","committed_date":"2026-12-05T14:20:30Z"}`), nil
			},
			wantBranch: "main",
			wantSHA:    "deadbeef",
			wantTime:   wantTime,
		},
		{
			name: "gitee commit api",
			repo: config.Repo{
				Name:   "gitee-pack",
				URL:    "https://gitee.com/owner/rime-pack",
				Branch: "master",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				want := "https://gitee.com/api/v5/repos/owner/rime-pack/commits/master"
				if r.URL.String() != want {
					t.Fatalf("URL = %q, want %q", r.URL.String(), want)
				}
				return jsonResp(http.StatusOK, `{"sha":"cafe1234","commit":{"committer":{"date":"2026-12-05T14:20:30Z"}}}`), nil
			},
			wantBranch: "master",
			wantSHA:    "cafe1234",
			wantTime:   wantTime,
		},
		{
			name: "direct zip uses HEAD Last-Modified",
			repo: config.Repo{
				Name: "direct-zip",
				URL:  "https://example.com/schemes/pack.zip",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodHead {
					t.Fatalf("method = %s, want HEAD", r.Method)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     http.Header{"Last-Modified": []string{wantTime.Format(http.TimeFormat)}},
				}, nil
			},
			wantTime: wantTime,
		},
		{
			name: "direct zip missing Last-Modified returns error",
			repo: config.Repo{
				Name: "no-header",
				URL:  "https://example.com/schemes/pack.zip",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     make(http.Header),
				}, nil
			},
			wantErr: true,
		},
		{
			name:    "empty url returns error",
			repo:    config.Repo{Name: "empty"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dl := &Downloader{
				Client: &http.Client{
					Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						if tc.handler == nil {
							t.Fatalf("unexpected HTTP request: %s %s", r.Method, r.URL.String())
						}
						return tc.handler(r)
					}),
				},
			}

			got, err := dl.CheckRepoUpdate(context.Background(), tc.repo)
			if (err != nil) != tc.wantErr {
				t.Fatalf("CheckRepoUpdate() err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if !got.UpdatedAt.Equal(tc.wantTime) {
				t.Fatalf("UpdatedAt = %v, want %v", got.UpdatedAt, tc.wantTime)
			}
			if got.Branch != tc.wantBranch {
				t.Fatalf("Branch = %q, want %q", got.Branch, tc.wantBranch)
			}
			if got.CommitSHA != tc.wantSHA {
				t.Fatalf("CommitSHA = %q, want %q", got.CommitSHA, tc.wantSHA)
			}
		})
	}
}

func TestCheckModelUpdate(t *testing.T) {
	wantTime := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	builtinModel := config.BuiltinLanguageModels()[0]

	tests := []struct {
		name     string
		model    config.LanguageModel
		handler  func(*http.Request) (*http.Response, error)
		wantTime time.Time
		wantErr  bool
	}{
		{
			name:  "github release asset api",
			model: builtinModel,
			handler: func(r *http.Request) (*http.Response, error) {
				want := "https://api.github.com/repos/amzxyz/rime-wanxiang-data/releases/tags/LTS"
				if r.URL.String() != want {
					t.Fatalf("URL = %q, want %q", r.URL.String(), want)
				}
				return jsonResp(http.StatusOK, `{"published_at":"2026-11-01T00:00:00Z","assets":[{"name":"other.gram","updated_at":"2026-11-02T00:00:00Z"},{"name":"wanxiang-lts-zh-hans.gram","updated_at":"2026-12-04T18:00:00Z"}]}`), nil
			},
			wantTime: wantTime,
		},
		{
			name:  "github release api rate limited falls back to HEAD",
			model: builtinModel,
			handler: func(r *http.Request) (*http.Response, error) {
				if r.Method == http.MethodGet {
					return jsonResp(http.StatusForbidden, `{"message":"rate limit"}`), nil
				}
				if r.Method == http.MethodHead && r.URL.String() == builtinModel.DownloadURL {
					return &http.Response{
						StatusCode: http.StatusOK,
						Body:       io.NopCloser(bytes.NewReader(nil)),
						Header:     http.Header{"Last-Modified": []string{wantTime.Format(http.TimeFormat)}},
					}, nil
				}
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
				return nil, nil
			},
			wantTime: wantTime,
		},
		{
			name: "generic http model uses HEAD Last-Modified",
			model: config.LanguageModel{
				Name:        "custom",
				DownloadURL: "https://example.com/models/custom.gram",
			},
			handler: func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodHead {
					t.Fatalf("method = %s, want HEAD", r.Method)
				}
				return &http.Response{
					StatusCode: http.StatusOK,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     http.Header{"Last-Modified": []string{wantTime.Format(http.TimeFormat)}},
				}, nil
			},
			wantTime: wantTime,
		},
		{
			name:    "empty download url returns error",
			model:   config.LanguageModel{Name: "empty"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dl := &Downloader{
				Client: &http.Client{
					Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
						if tc.handler == nil {
							t.Fatalf("unexpected HTTP request: %s %s", r.Method, r.URL.String())
						}
						return tc.handler(r)
					}),
				},
			}

			got, err := dl.CheckModelUpdate(context.Background(), tc.model)
			if (err != nil) != tc.wantErr {
				t.Fatalf("CheckModelUpdate() err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.wantErr {
				return
			}
			if !got.UpdatedAt.Equal(tc.wantTime) {
				t.Fatalf("UpdatedAt = %v, want %v", got.UpdatedAt, tc.wantTime)
			}
		})
	}
}

func jsonResp(status int, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Body:       io.NopCloser(bytes.NewBufferString(body)),
		Header:     http.Header{"Content-Type": []string{"application/json"}},
	}
}
