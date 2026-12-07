package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"rimetail/internal/config"
	"rimetail/internal/deployer"
	"rimetail/internal/downloader"
)

type stubRunner struct {
	dlDir     string
	deployRes *deployer.Result
	lastOpts  deployer.Options
}

func (s *stubRunner) Download(_ context.Context, repo config.Repo, onProgress downloader.ProgressFunc) (*downloader.Result, error) {
	if onProgress != nil {
		onProgress(downloader.Progress{
			Stage:      downloader.StageDownloading,
			Downloaded: 512,
			Total:      1024,
		})
		onProgress(downloader.Progress{
			Stage:      downloader.StageExtracting,
			Downloaded: 1024,
			Total:      1024,
		})
	}
	return &downloader.Result{
		Dir:        s.dlDir,
		ArchiveURL: repo.URL + "/archive/refs/heads/main.zip",
		Bytes:      1024,
	}, nil
}

func (s *stubRunner) Deploy(opts deployer.Options) (*deployer.Result, error) {
	s.lastOpts = opts
	if opts.OnProgress != nil {
		opts.OnProgress(deployer.Progress{
			CurrentFile: filepath.Join(opts.TargetDir, "dicts", "rime_mint.dict.yaml"),
			Done:        1,
			Total:       2,
		})
		opts.OnProgress(deployer.Progress{
			CurrentFile: filepath.Join(opts.TargetDir, "default.yaml"),
			Done:        2,
			Total:       2,
		})
	}
	return s.deployRes, nil
}

func TestModelBackupOffByDefaultAndToggle(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := NewModel(store, config.Config{}, t.TempDir(), &stubRunner{})

	if m.backup {
		t.Fatal("expected backup to be off by default")
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = next.(Model)
	if !m.backup {
		t.Fatal("expected backup to toggle on after pressing 'b'")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	m = next.(Model)
	if m.backup {
		t.Fatal("expected backup to toggle off after pressing 'b' again")
	}
}

func TestModelAddAndDeleteCustomRepo(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := NewModel(store, config.Config{}, t.TempDir(), &stubRunner{})

	// Builtin oh-my-rime cannot be deleted.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if !strings.Contains(m.errMsg, "builtin") {
		t.Fatalf("expected builtin deletion error, got %q", m.errMsg)
	}

	// Open add repo form.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = next.(Model)
	if m.state != viewAddRepo {
		t.Fatalf("expected viewAddRepo, got %v", m.state)
	}

	m.addInputs[0].SetValue("rime-ice")
	m.addInputs[1].SetValue("https://github.com/iDvel/rime-ice")
	m.addInputs[2].SetValue("main")

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(Model)
	if m.state != viewList {
		t.Fatalf("expected viewList after submit, got %v (err=%q)", m.state, m.errMsg)
	}
	if len(m.repos()) != 2 {
		t.Fatalf("expected 2 repos after add, got %d", len(m.repos()))
	}

	// Cursor moved to newly added custom repo; pressing 'd' deletes it.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if len(m.repos()) != 1 {
		t.Fatalf("expected 1 repo after deleting custom repo, got %d", len(m.repos()))
	}
}

func TestModelDeployFlow(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	targetDir := t.TempDir()
	runner := &stubRunner{
		dlDir: t.TempDir(),
		deployRes: &deployer.Result{
			DeployedFiles:    5,
			SkippedProtected: []string{"default.custom.yaml"},
			SkippedMetadata:  1,
		},
	}

	m := NewModel(store, config.Config{}, targetDir, runner)

	// Enter opens confirmation view for builtin oh-my-rime.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.state != viewConfirm {
		t.Fatalf("expected viewConfirm, got %v", m.state)
	}

	// Confirm deploy.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	if m.state != viewDeploying {
		t.Fatalf("expected viewDeploying, got %v", m.state)
	}

	// Drain channel events to completion.
	for ev := range m.deployCh {
		next, _ = m.Update(ev)
		m = next.(Model)
	}

	if m.state != viewResult {
		t.Fatalf("expected viewResult, got %v", m.state)
	}
	if m.lastErr != nil {
		t.Fatalf("unexpected deploy error: %v", m.lastErr)
	}
	if runner.lastOpts.Backup {
		t.Fatal("expected deploy to run with Backup=false by default")
	}
	if !strings.Contains(m.View(), "Deploy Complete") {
		t.Fatalf("expected result view to show Deploy Complete, got:\n%s", m.View())
	}
}

func TestViewsWrapToTerminalWidth(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	longTarget := `C:\Users\Administrator\AppData\Roaming\Rime\VeryLongCustomDirectoryName`
	m := NewModel(store, config.Config{}, longTarget, &stubRunner{})

	for _, width := range []int{40, 60, 80} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		sized := next.(Model)
		sized.activeRepo = sized.repos()[0]
		sized.phase = phaseDeploying
		sized.deployStage = "Deploying scheme files..."
		sized.dlBytes = 2048
		sized.dlTotal = 4096
		sized.filesDone = 12
		sized.filesTotal = 25
		sized.currentFile = longTarget + `\dicts\rime_mint_extra_long_dictionary_name.dict.yaml`
		sized.lastResult = &deployer.Result{
			DeployedFiles:    42,
			SkippedProtected: []string{"default.custom.yaml", "weasel.custom.yaml"},
			BackupDir:        longTarget + ".backup-20261207-150507",
		}

		states := []struct {
			name  string
			state viewState
		}{
			{"list", viewList},
			{"add", viewAddRepo},
			{"editTarget", viewEditTarget},
			{"confirm", viewConfirm},
			{"deploying", viewDeploying},
			{"result", viewResult},
		}

		for _, st := range states {
			sized.state = st.state
			view := sized.View()
			for i, line := range strings.Split(view, "\n") {
				if w := lipgloss.Width(line); w > width {
					t.Errorf("state=%s width=%d line %d exceeds width (%d > %d): %q", st.name, width, i+1, w, width, line)
				}
			}
		}
	}
}

func TestTruncateMiddle(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		maxWidth int
		wantKeep string
	}{
		{
			name:     "fits unchanged",
			input:    "dicts/mint.yaml",
			maxWidth: 30,
			wantKeep: "dicts/mint.yaml",
		},
		{
			name:     "long windows path omits middle",
			input:    `C:\Users\Administrator\AppData\Roaming\Rime\dicts\rime_mint.dict.yaml`,
			maxWidth: 36,
			wantKeep: "rime_mint.dict.yaml",
		},
		{
			name:     "cjk filename respects display width",
			input:    `/home/user/.local/share/fcitx5/rime/dicts/薄荷拼音词库.dict.yaml`,
			maxWidth: 32,
			wantKeep: ".dict.yaml",
		},
		{
			name:     "very narrow width",
			input:    "abcdef",
			maxWidth: 3,
			wantKeep: "...",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := truncateMiddle(tc.input, tc.maxWidth)
			if w := lipgloss.Width(got); w > tc.maxWidth {
				t.Fatalf("truncateMiddle(%q, %d) width=%d > %d: %q", tc.input, tc.maxWidth, w, tc.maxWidth, got)
			}
			if !strings.Contains(got, tc.wantKeep) {
				t.Fatalf("truncateMiddle(%q, %d) = %q, want substring %q", tc.input, tc.maxWidth, got, tc.wantKeep)
			}
			if lipgloss.Width(tc.input) > tc.maxWidth && tc.maxWidth > 3 && !strings.Contains(got, "...") {
				t.Fatalf("expected middle ellipsis in %q", got)
			}
		})
	}
}

func TestViewDeployingShowsDownloadAndReplaceProgress(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := NewModel(store, config.Config{}, t.TempDir(), &stubRunner{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 50, Height: 24})
	m = next.(Model)
	m.state = viewDeploying

	// Download phase with known total shows progress bar & percentage.
	m.phase = phaseDownloading
	m.deployStage = "Downloading oh-my-rime..."
	m.dlBytes = 5 * 1024 * 1024
	m.dlTotal = 10 * 1024 * 1024
	dlView := m.View()
	if !strings.Contains(dlView, "50%") || !strings.Contains(dlView, "█") {
		t.Fatalf("expected download progress bar and 50%%, got:\n%s", dlView)
	}

	// Deploy phase shows file progress and middle-truncated replacing path.
	m.phase = phaseDeploying
	m.deployStage = "Deploying scheme files..."
	m.filesDone = 3
	m.filesTotal = 6
	m.currentFile = `C:\Users\Administrator\AppData\Roaming\Rime\dicts\very_long_rime_mint.dict.yaml`
	depView := m.View()
	if !strings.Contains(depView, "Replacing: ") || !strings.Contains(depView, "...") || !strings.Contains(depView, "(3 / 6 files)") {
		t.Fatalf("expected replacing path with middle ellipsis and file count, got:\n%s", depView)
	}
}
