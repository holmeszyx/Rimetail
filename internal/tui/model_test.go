package tui

import (
	"context"
	"errors"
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
	dlDir              string
	deployRes          *deployer.Result
	lastOpts           deployer.Options
	lastModel          config.LanguageModel
	downloadCalls      int
	downloadModelCalls int
	deployCalls        int
	cleanupCalls       int
	downloadErrs       []error
	deployErrs         []error
}

func (s *stubRunner) Download(_ context.Context, repo config.Repo, onProgress downloader.ProgressFunc) (*downloader.Result, error) {
	s.downloadCalls++
	if len(s.downloadErrs) > 0 {
		err := s.downloadErrs[0]
		s.downloadErrs = s.downloadErrs[1:]
		if err != nil {
			return nil, err
		}
	}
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
		Cleanup: func() {
			s.cleanupCalls++
		},
	}, nil
}

func (s *stubRunner) DownloadModel(_ context.Context, model config.LanguageModel, onProgress downloader.ProgressFunc) (*downloader.Result, error) {
	s.downloadModelCalls++
	s.lastModel = model
	if len(s.downloadErrs) > 0 {
		err := s.downloadErrs[0]
		s.downloadErrs = s.downloadErrs[1:]
		if err != nil {
			return nil, err
		}
	}
	if onProgress != nil {
		onProgress(downloader.Progress{
			Stage:      downloader.StageDownloading,
			Downloaded: 1024,
			Total:      2048,
		})
	}
	return &downloader.Result{
		Dir:        s.dlDir,
		ArchiveURL: model.DownloadURL,
		Bytes:      2048,
		Cleanup: func() {
			s.cleanupCalls++
		},
	}, nil
}

func (s *stubRunner) Deploy(opts deployer.Options) (*deployer.Result, error) {
	s.deployCalls++
	s.lastOpts = opts
	if len(s.deployErrs) > 0 {
		err := s.deployErrs[0]
		s.deployErrs = s.deployErrs[1:]
		if err != nil {
			return nil, err
		}
	}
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

func TestModelManageAndDeployLanguageModels(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	targetDir := t.TempDir()
	runner := &stubRunner{
		dlDir: t.TempDir(),
		deployRes: &deployer.Result{
			DeployedFiles: 1,
		},
	}
	m := NewModel(store, config.Config{}, targetDir, runner)

	// Switch to Language Models tab.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(Model)
	if m.activeTab != tabModels {
		t.Fatalf("expected tabModels after Tab, got %v", m.activeTab)
	}

	// Builtin wanxiang-lts-zh-hans cannot be deleted.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if !strings.Contains(m.errMsg, "builtin") {
		t.Fatalf("expected builtin deletion error, got %q", m.errMsg)
	}

	// Add a custom language model.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	m = next.(Model)
	if m.state != viewAddModel {
		t.Fatalf("expected viewAddModel, got %v", m.state)
	}
	m.addModelInputs[0].SetValue("custom-gram")
	m.addModelInputs[1].SetValue("https://example.com/custom.gram")
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m = next.(Model)
	if m.state != viewList {
		t.Fatalf("expected viewList after submit, got %v (err=%q)", m.state, m.errMsg)
	}
	if len(m.models()) != 2 {
		t.Fatalf("expected 2 language models after add, got %d", len(m.models()))
	}

	// Delete newly added custom model.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if len(m.models()) != 1 {
		t.Fatalf("expected 1 language model after delete, got %d", len(m.models()))
	}

	// Deploy builtin language model.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	if m.state != viewConfirm || m.activeKind != deployKindModel {
		t.Fatalf("expected viewConfirm for model, got state=%v kind=%v", m.state, m.activeKind)
	}
	confirmView := m.View()
	if !strings.Contains(confirmView, "wanxiang-lts-zh-hans.gram") {
		t.Fatalf("expected confirm view to display target .gram file, got:\n%s", confirmView)
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	if m.state != viewDeploying {
		t.Fatalf("expected viewDeploying, got %v", m.state)
	}
	for ev := range m.deployCh {
		next, _ = m.Update(ev)
		m = next.(Model)
	}

	if m.state != viewResult {
		t.Fatalf("expected viewResult, got %v", m.state)
	}
	if m.lastErr != nil {
		t.Fatalf("unexpected model deploy error: %v", m.lastErr)
	}
	if runner.lastModel.DownloadURL != "https://github.com/amzxyz/rime-wanxiang-data/releases/download/LTS/wanxiang-lts-zh-hans.gram" {
		t.Fatalf("unexpected downloaded model URL: %q", runner.lastModel.DownloadURL)
	}
	resView := m.View()
	if !strings.Contains(resView, "Deploy Complete") || !strings.Contains(resView, "wanxiang-lts-zh-hans") {
		t.Fatalf("unexpected result view:\n%s", resView)
	}
}

func TestModelRetryAfterDeployFailureAvoidsRedownload(t *testing.T) {
	tests := []struct {
		name      string
		useModels bool
	}{
		{name: "scheme repo", useModels: false},
		{name: "language model", useModels: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
			dlDir := t.TempDir()
			runner := &stubRunner{
				dlDir:      dlDir,
				deployErrs: []error{errors.New("file locked by RIME")},
				deployRes:  &deployer.Result{DeployedFiles: 1},
			}
			m := NewModel(store, config.Config{}, t.TempDir(), runner)

			if tc.useModels {
				next, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
				m = next.(Model)
			}

			// Enter confirm and start deploy.
			next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			m = next.(Model)
			next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
			m = next.(Model)

			for ev := range m.deployCh {
				next, _ = m.Update(ev)
				m = next.(Model)
			}

			if m.state != viewResult || m.lastErr == nil {
				t.Fatalf("expected failed viewResult, got state=%v err=%v", m.state, m.lastErr)
			}
			if m.cachedDownload == nil {
				t.Fatal("expected downloaded artifacts to be cached on deploy failure")
			}
			if runner.cleanupCalls != 0 {
				t.Fatalf("expected cleanup not called while cached, got %d", runner.cleanupCalls)
			}
			failView := m.View()
			if !strings.Contains(failView, "r retry deploy") || !strings.Contains(failView, "without redownloading") {
				t.Fatalf("expected cached retry hint in failure view, got:\n%s", failView)
			}

			// Press 'r' to retry deploy without redownloading.
			next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
			m = next.(Model)
			if m.state != viewDeploying {
				t.Fatalf("expected viewDeploying after retry, got %v", m.state)
			}
			if m.phase != phaseDeploying {
				t.Fatalf("expected retry with cached artifacts to skip downloading phase, got phase=%v", m.phase)
			}
			for ev := range m.deployCh {
				next, _ = m.Update(ev)
				m = next.(Model)
			}

			if m.state != viewResult || m.lastErr != nil {
				t.Fatalf("expected successful viewResult after retry, got state=%v err=%v", m.state, m.lastErr)
			}
			if tc.useModels {
				if runner.downloadModelCalls != 1 {
					t.Fatalf("DownloadModel calls = %d, want 1", runner.downloadModelCalls)
				}
			} else {
				if runner.downloadCalls != 1 {
					t.Fatalf("Download calls = %d, want 1", runner.downloadCalls)
				}
			}
			if runner.deployCalls != 2 {
				t.Fatalf("Deploy calls = %d, want 2", runner.deployCalls)
			}
			if runner.lastOpts.SourceDir != dlDir {
				t.Fatalf("retry SourceDir = %q, want %q", runner.lastOpts.SourceDir, dlDir)
			}
			if runner.cleanupCalls != 1 {
				t.Fatalf("expected cached download to be cleaned up on success, cleanupCalls = %d", runner.cleanupCalls)
			}
			if m.cachedDownload != nil {
				t.Fatal("expected cachedDownload to be cleared after success")
			}
		})
	}
}

func TestModelCleansUpCachedDownloadOnBackAndRetriesAfterDownloadError(t *testing.T) {
	// Leaving failure screen cleans up cached artifacts.
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	runner := &stubRunner{
		dlDir:      t.TempDir(),
		deployErrs: []error{errors.New("permission denied")},
		deployRes:  &deployer.Result{DeployedFiles: 1},
	}
	m := NewModel(store, config.Config{}, t.TempDir(), runner)

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	for ev := range m.deployCh {
		next, _ = m.Update(ev)
		m = next.(Model)
	}
	if runner.cleanupCalls != 0 {
		t.Fatalf("expected cleanupCalls=0 before leaving result, got %d", runner.cleanupCalls)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	if m.state != viewList {
		t.Fatalf("expected viewList after esc, got %v", m.state)
	}
	if runner.cleanupCalls != 1 || m.cachedDownload != nil {
		t.Fatalf("expected cleanup on esc (cleanupCalls=%d, cached=%v)", runner.cleanupCalls, m.cachedDownload)
	}

	// Retry after a download error re-runs download.
	runner2 := &stubRunner{
		dlDir:        t.TempDir(),
		downloadErrs: []error{errors.New("network timeout")},
		deployRes:    &deployer.Result{DeployedFiles: 2},
	}
	m2 := NewModel(store, config.Config{}, t.TempDir(), runner2)
	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m2 = next.(Model)
	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m2 = next.(Model)
	for ev := range m2.deployCh {
		next, _ = m2.Update(ev)
		m2 = next.(Model)
	}
	if m2.lastErr == nil || m2.cachedDownload != nil {
		t.Fatalf("expected download error with nil cache, err=%v cache=%v", m2.lastErr, m2.cachedDownload)
	}

	next, _ = m2.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m2 = next.(Model)
	for ev := range m2.deployCh {
		next, _ = m2.Update(ev)
		m2 = next.(Model)
	}
	if m2.lastErr != nil {
		t.Fatalf("expected retry after download failure to succeed, got %v", m2.lastErr)
	}
	if runner2.downloadCalls != 2 || runner2.deployCalls != 1 {
		t.Fatalf("got downloadCalls=%d deployCalls=%d, want 2 and 1", runner2.downloadCalls, runner2.deployCalls)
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
		sized.activeModel = sized.models()[0]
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
			name   string
			state  viewState
			tab    listTab
			kind   deployTargetKind
			err    error
			cached *downloader.Result
		}{
			{"list-schemes", viewList, tabSchemes, deployKindRepo, nil, nil},
			{"list-models", viewList, tabModels, deployKindModel, nil, nil},
			{"add-repo", viewAddRepo, tabSchemes, deployKindRepo, nil, nil},
			{"add-model", viewAddModel, tabModels, deployKindModel, nil, nil},
			{"editTarget", viewEditTarget, tabSchemes, deployKindRepo, nil, nil},
			{"confirm-repo", viewConfirm, tabSchemes, deployKindRepo, nil, nil},
			{"confirm-model", viewConfirm, tabModels, deployKindModel, nil, nil},
			{"deploying", viewDeploying, tabSchemes, deployKindRepo, nil, nil},
			{"result-repo", viewResult, tabSchemes, deployKindRepo, nil, nil},
			{"result-model", viewResult, tabModels, deployKindModel, nil, nil},
			{"result-failed", viewResult, tabSchemes, deployKindRepo, errors.New("network timeout"), nil},
			{"result-failed-cached", viewResult, tabModels, deployKindModel, errors.New("file locked"), &downloader.Result{Dir: longTarget}},
		}

		for _, st := range states {
			sized.state = st.state
			sized.activeTab = st.tab
			sized.activeKind = st.kind
			sized.lastErr = st.err
			sized.cachedDownload = st.cached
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
