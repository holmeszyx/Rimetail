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
	if res.Branch != "master" {
		t.Fatalf("res.Branch = %q, want master", res.Branch)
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

func TestDownloadModelGramFile(t *testing.T) {
	payload := []byte("fake-octagram-model-binary")
	model := config.BuiltinLanguageModels()[0]

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.String() != model.DownloadURL {
				t.Fatalf("unexpected download URL: %s", r.URL.String())
			}
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(payload)),
				Body:          io.NopCloser(bytes.NewReader(payload)),
				Header:        http.Header{"Content-Type": []string{"application/octet-stream"}},
			}, nil
		}),
	}

	dl := &Downloader{Client: client}
	var downloadCalls, extractCalls int
	res, err := dl.DownloadModel(context.Background(), model, func(p Progress) {
		switch p.Stage {
		case StageDownloading:
			downloadCalls++
		case StageExtracting:
			extractCalls++
		}
	})
	if err != nil {
		t.Fatalf("DownloadModel failed: %v", err)
	}
	defer res.Cleanup()

	if downloadCalls == 0 {
		t.Fatal("expected download progress callback to be invoked")
	}
	if extractCalls != 0 {
		t.Fatalf("expected no extract calls for .gram file, got %d", extractCalls)
	}
	if res.Bytes != int64(len(payload)) {
		t.Fatalf("Bytes = %d, want %d", res.Bytes, len(payload))
	}

	got, err := os.ReadFile(filepath.Join(res.Dir, "wanxiang-lts-zh-hans.gram"))
	if err != nil {
		t.Fatalf("read downloaded model: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("downloaded model = %q, want %q", got, payload)
	}
}

func TestDownloadModelZipArchive(t *testing.T) {
	zipData := makeTestZip(t, map[string]string{
		"bundle/custom.gram": "zipped-model",
	})

	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode:    http.StatusOK,
				ContentLength: int64(len(zipData)),
				Body:          io.NopCloser(bytes.NewReader(zipData)),
				Header:        http.Header{"Content-Type": []string{"application/zip"}},
			}, nil
		}),
	}

	dl := &Downloader{Client: client}
	var extractCalls int
	res, err := dl.DownloadModel(context.Background(), config.LanguageModel{
		Name:        "zipped",
		DownloadURL: "https://example.com/custom-model.zip",
	}, func(p Progress) {
		if p.Stage == StageExtracting {
			extractCalls++
		}
	})
	if err != nil {
		t.Fatalf("DownloadModel zip failed: %v", err)
	}
	defer res.Cleanup()

	if extractCalls == 0 {
		t.Fatal("expected extract progress callback for .zip model")
	}
	got, err := os.ReadFile(filepath.Join(res.Dir, "custom.gram"))
	if err != nil {
		t.Fatalf("read extracted model: %v", err)
	}
	if string(got) != "zipped-model" {
		t.Fatalf("extracted model = %q, want zipped-model", string(got))
	}
}

func TestDownloadModelValidationErrors(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusNotFound,
				Body:       io.NopCloser(bytes.NewReader(nil)),
				Header:     make(http.Header),
			}, nil
		}),
	}
	dl := &Downloader{Client: client}

	tests := []struct {
		name  string
		model config.LanguageModel
	}{
		{
			name:  "empty url",
			model: config.LanguageModel{Name: "empty"},
		},
		{
			name:  "unsupported scheme",
			model: config.LanguageModel{Name: "ftp", DownloadURL: "ftp://example.com/m.gram"},
		},
		{
			name:  "missing host",
			model: config.LanguageModel{Name: "nohost", DownloadURL: "https:///m.gram"},
		},
		{
			name:  "invalid filename",
			model: config.LanguageModel{Name: "evil", DownloadURL: "https://example.com/m.gram", Filename: "../m.gram"},
		},
		{
			name:  "http 404",
			model: config.LanguageModel{Name: "missing", DownloadURL: "https://example.com/missing.gram"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := dl.DownloadModel(context.Background(), tc.model, nil); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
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
