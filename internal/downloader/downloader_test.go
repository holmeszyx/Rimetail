package downloader

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"rimetail/internal/config"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestArchiveURLs(t *testing.T) {
	tests := []struct {
		name    string
		repo    config.Repo
		want    []string
		wantErr bool
	}{
		{
			name: "github default branches",
			repo: config.Repo{URL: "https://github.com/Mintimate/oh-my-rime"},
			want: []string{
				"https://github.com/Mintimate/oh-my-rime/archive/refs/heads/main.zip",
				"https://github.com/Mintimate/oh-my-rime/archive/refs/heads/master.zip",
			},
		},
		{
			name: "github explicit branch and .git suffix",
			repo: config.Repo{URL: "https://github.com/Mintimate/oh-my-rime.git", Branch: "dev"},
			want: []string{
				"https://github.com/Mintimate/oh-my-rime/archive/refs/heads/dev.zip",
			},
		},
		{
			name: "github branch with slash",
			repo: config.Repo{URL: "https://github.com/Mintimate/oh-my-rime", Branch: "release/v2"},
			want: []string{
				"https://github.com/Mintimate/oh-my-rime/archive/refs/heads/release/v2.zip",
			},
		},
		{
			name: "direct zip url",
			repo: config.Repo{URL: "https://example.com/schemes/custom.zip"},
			want: []string{"https://example.com/schemes/custom.zip"},
		},
		{
			name: "gitlab url",
			repo: config.Repo{URL: "https://gitlab.com/team/rime-pack", Branch: "main"},
			want: []string{"https://gitlab.com/team/rime-pack/-/archive/main/rime-pack-main.zip"},
		},
		{
			name:    "empty url",
			repo:    config.Repo{URL: ""},
			wantErr: true,
		},
		{
			name:    "missing host",
			repo:    config.Repo{URL: "https:///owner/repo"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ArchiveURLs(tc.repo)
			if (err != nil) != tc.wantErr {
				t.Fatalf("ArchiveURLs() err = %v, wantErr %v", err, tc.wantErr)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("ArchiveURLs() = %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("ArchiveURLs()[%d] = %q, want %q", i, got[i], tc.want[i])
				}
			}
		})
	}
}

func TestDownloadAndExtractWithFallback(t *testing.T) {
	zipData := makeTestZip(t, map[string]string{
		"oh-my-rime-master/default.yaml":         "config_version: '1.0'\n",
		"oh-my-rime-master/dicts/mint.dict.yaml": "name: mint\n",
	})

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/Mintimate/oh-my-rime/archive/refs/heads/main.zip" {
				return &http.Response{
					StatusCode: http.StatusNotFound,
					Body:       io.NopCloser(bytes.NewReader(nil)),
					Header:     make(http.Header),
				}, nil
			}
			if r.URL.Path == "/Mintimate/oh-my-rime/archive/refs/heads/master.zip" {
				return &http.Response{
					StatusCode:    http.StatusOK,
					ContentLength: int64(len(zipData)),
					Body:          io.NopCloser(bytes.NewReader(zipData)),
					Header:        http.Header{"Content-Type": []string{"application/zip"}},
				}, nil
			}
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(bytes.NewReader(nil)),
				Header:     make(http.Header),
			}, nil
		}),
	}

	dl := &Downloader{Client: client}
	var downloadCalls, extractCalls int
	res, err := dl.Download(context.Background(), config.Repo{
		Name: "oh-my-rime",
		URL:  "https://github.com/Mintimate/oh-my-rime",
	}, func(p Progress) {
		switch p.Stage {
		case StageDownloading:
			downloadCalls++
		case StageExtracting:
			extractCalls++
		}
	})
	if err != nil {
		t.Fatalf("Download failed: %v", err)
	}
	defer res.Cleanup()

	if downloadCalls == 0 {
		t.Fatal("expected download progress callback to be invoked")
	}
	if extractCalls == 0 {
		t.Fatal("expected extract progress callback to be invoked")
	}

	gotDefault, err := os.ReadFile(filepath.Join(res.Dir, "default.yaml"))
	if err != nil {
		t.Fatalf("expected default.yaml at extracted root: %v", err)
	}
	if string(gotDefault) != "config_version: '1.0'\n" {
		t.Fatalf("unexpected default.yaml content: %q", string(gotDefault))
	}
	if _, err := os.Stat(filepath.Join(res.Dir, "dicts", "mint.dict.yaml")); err != nil {
		t.Fatalf("expected nested dict file: %v", err)
	}
}

func TestExtractZipRejectsZipSlip(t *testing.T) {
	zipData := makeTestZip(t, map[string]string{
		"../evil.txt": "pwned",
	})
	zipPath := filepath.Join(t.TempDir(), "evil.zip")
	if err := os.WriteFile(zipPath, zipData, 0o644); err != nil {
		t.Fatalf("write zip: %v", err)
	}
	if err := extractZip(zipPath, filepath.Join(t.TempDir(), "out")); err == nil {
		t.Fatal("expected Zip Slip archive to be rejected")
	}
}

func makeTestZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	return buf.Bytes()
}
