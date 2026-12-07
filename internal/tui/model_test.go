package tui

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
	checkRepoCalls     int
	checkModelCalls    int
	downloadErrs       []error
	deployErrs         []error
	repoUpdateFn       func(config.Repo) (*downloader.UpdateInfo, error)
	modelUpdateFn      func(config.LanguageModel) (*downloader.UpdateInfo, error)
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
	branch := repo.Branch
	if branch == "" {
		branch = "main"
	}
	return &downloader.Result{
		Dir:        s.dlDir,
		ArchiveURL: repo.URL + "/archive/refs/heads/" + branch + ".zip",
		Branch:     branch,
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

func (s *stubRunner) CheckRepoUpdate(_ context.Context, repo config.Repo) (*downloader.UpdateInfo, error) {
	s.checkRepoCalls++
	if s.repoUpdateFn != nil {
		return s.repoUpdateFn(repo)
	}
	return &downloader.UpdateInfo{
		UpdatedAt: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
		Branch:    repo.Branch,
		CommitSHA: "abcdef1234567",
	}, nil
}

func (s *stubRunner) CheckModelUpdate(_ context.Context, model config.LanguageModel) (*downloader.UpdateInfo, error) {
	s.checkModelCalls++
	if s.modelUpdateFn != nil {
		return s.modelUpdateFn(model)
	}
	return &downloader.UpdateInfo{
		UpdatedAt: time.Date(2026, 12, 5, 12, 0, 0, 0, time.UTC),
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

	// Hiding the only repo (builtin oh-my-rime) restores all builtin repos.
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if m.errMsg != "" {
		t.Fatalf("unexpected error hiding sole builtin repo: %q", m.errMsg)
	}
	if len(m.repos()) != 1 || m.repos()[0].Name != "oh-my-rime" {
		t.Fatalf("expected builtin repo to reappear when category becomes empty, got %+v", m.repos())
	}
	if !strings.Contains(m.statusMsg, "restored") {
		t.Fatalf("expected restore status message, got %q", m.statusMsg)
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

	// Move cursor back to builtin oh-my-rime and hide it with the Delete key.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDelete})
	m = next.(Model)
	if len(m.repos()) != 1 || m.repos()[0].Name != "rime-ice" {
		t.Fatalf("expected builtin repo to be hidden leaving only rime-ice, got %+v", m.repos())
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("store.Load failed: %v", err)
	}
	if len(loaded.HiddenBuiltinRepos) != 1 || loaded.HiddenBuiltinRepos[0] != "oh-my-rime" {
		t.Fatalf("expected persisted HiddenBuiltinRepos=[oh-my-rime], got %v", loaded.HiddenBuiltinRepos)
	}

	// Deleting the last remaining repo in this category restores builtin repos.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if len(m.repos()) != 1 || !m.repos()[0].Builtin || m.repos()[0].Name != "oh-my-rime" {
		t.Fatalf("expected builtin repo to reappear after deleting last repo, got %+v", m.repos())
	}
	loaded, err = store.Load()
	if err != nil {
		t.Fatalf("store.Load failed: %v", err)
	}
	if len(loaded.HiddenBuiltinRepos) != 0 {
		t.Fatalf("expected HiddenBuiltinRepos cleared after restore, got %v", loaded.HiddenBuiltinRepos)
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

	// Hiding the only builtin language model restores all builtin language models.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if m.errMsg != "" {
		t.Fatalf("unexpected error hiding sole builtin model: %q", m.errMsg)
	}
	if len(m.models()) != 1 || !m.models()[0].Builtin {
		t.Fatalf("expected builtin language model to reappear, got %+v", m.models())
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

	// Hide builtin model while custom model exists, then delete custom model to restore builtin.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if len(m.models()) != 1 || m.models()[0].Name != "custom-gram" {
		t.Fatalf("expected builtin model hidden leaving custom-gram, got %+v", m.models())
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	m = next.(Model)
	if len(m.models()) != 1 || !m.models()[0].Builtin || m.models()[0].Name != "wanxiang-lts-zh-hans" {
		t.Fatalf("expected builtin language model to reappear after deleting last model, got %+v", m.models())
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
		config.RecordDeployment(&sized.cfg, config.DeploymentRecord{
			Kind:          config.DeployKindRepo,
			Name:          sized.activeRepo.Name,
			URL:           sized.activeRepo.URL,
			Branch:        sized.activeRepo.Branch,
			TargetDir:     longTarget,
			DeployedAt:    time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC),
			FilesDeployed: 42,
		})
		config.RecordDeployment(&sized.cfg, config.DeploymentRecord{
			Kind:          config.DeployKindModel,
			Name:          sized.activeModel.Name,
			URL:           sized.activeModel.DownloadURL,
			TargetDir:     longTarget,
			DeployedAt:    time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC),
			FilesDeployed: 1,
		})
		sized.updateChecks[repoCheckKey(sized.activeRepo)] = updateCheckState{
			info: &downloader.UpdateInfo{
				UpdatedAt: time.Date(2026, 12, 7, 9, 30, 0, 0, time.UTC),
				Branch:    "main",
				CommitSHA: "abcdef1234567",
			},
		}
		sized.updateChecks[modelCheckKey(sized.activeModel)] = updateCheckState{
			info: &downloader.UpdateInfo{
				UpdatedAt: time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC),
			},
		}
		sized.lastDeployedAt = time.Date(2026, 12, 7, 15, 5, 0, 0, time.UTC)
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

func runUpdateCmd(t *testing.T, cmd tea.Cmd, m Model) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	switch msg := msg.(type) {
	case tea.BatchMsg:
		for _, sub := range msg {
			if sub == nil {
				continue
			}
			subMsg := sub()
			if _, ok := subMsg.(updateCheckMsg); ok {
				next, _ := m.Update(subMsg)
				m = next.(Model)
			}
		}
	case updateCheckMsg:
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func TestModelDeployRecordsLastDeploymentAndChecksUpdates(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	targetDir := t.TempDir()

	remoteTime := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	deployBefore := time.Date(2026, 12, 5, 10, 0, 0, 0, time.UTC)
	deployAfter := time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)

	runner := &stubRunner{
		dlDir: t.TempDir(),
		deployRes: &deployer.Result{
			DeployedFiles: 7,
		},
		repoUpdateFn: func(repo config.Repo) (*downloader.UpdateInfo, error) {
			if repo.Name == "broken-repo" {
				return nil, errors.New("API timeout")
			}
			return &downloader.UpdateInfo{
				UpdatedAt: remoteTime,
				Branch:    "main",
				CommitSHA: "abcdef1234567890",
			}, nil
		},
		modelUpdateFn: func(model config.LanguageModel) (*downloader.UpdateInfo, error) {
			return &downloader.UpdateInfo{
				UpdatedAt: remoteTime,
			}, nil
		},
	}

	var cfg config.Config
	if err := config.AddCustomRepo(&cfg, config.Repo{
		Name: "rime-ice",
		URL:  "https://github.com/iDvel/rime-ice",
	}); err != nil {
		t.Fatalf("AddCustomRepo: %v", err)
	}
	if err := config.AddCustomRepo(&cfg, config.Repo{
		Name: "broken-repo",
		URL:  "https://github.com/example/broken-repo",
	}); err != nil {
		t.Fatalf("AddCustomRepo: %v", err)
	}

	currentNow := deployBefore
	m := NewModel(store, cfg, targetDir, runner)
	m.now = func() time.Time { return currentNow }

	// 1. Before any deployment, manual check shows remote updated datetime without upgradable/up-to-date.
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = next.(Model)
	if !m.hasCheckingUpdates() {
		t.Fatal("expected checking state immediately after pressing 'u'")
	}
	m = runUpdateCmd(t, cmd, m)
	if m.hasCheckingUpdates() {
		t.Fatal("expected checking state to clear after updateCheckMsg")
	}
	view := m.View()
	wantDate := formatDateTime(remoteTime)
	if !strings.Contains(view, wantDate) || !strings.Contains(view, "abcdef1") {
		t.Fatalf("expected remote updated datetime %q and short SHA in view:\n%s", wantDate, view)
	}
	if strings.Contains(view, "Upgradable") || strings.Contains(view, "Up to date") || strings.Contains(view, "[upgradable]") || strings.Contains(view, "[up to date]") {
		t.Fatalf("expected no upgrade status without a matching deployment record:\n%s", view)
	}

	// 2. Deploy at deployBefore (< remoteTime) -> records deployment and shows Upgradable.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	for ev := range m.deployCh {
		next, _ = m.Update(ev)
		m = next.(Model)
	}
	if m.state != viewResult || m.lastErr != nil {
		t.Fatalf("expected successful deploy, state=%v err=%v", m.state, m.lastErr)
	}
	if !strings.Contains(m.View(), "Deployed At:") {
		t.Fatalf("expected Deployed At in result view:\n%s", m.View())
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("store.Load failed: %v", err)
	}
	rec := config.LastRepoDeployment(loaded, m.repos()[0], targetDir)
	if rec == nil || !rec.DeployedAt.Equal(deployBefore) || rec.FilesDeployed != 7 || rec.Branch != "main" {
		t.Fatalf("unexpected persisted deployment record: %+v", rec)
	}

	// Return to list: oh-my-rime has matching deployment older than remoteTime -> Upgradable.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	view = m.View()
	if !strings.Contains(view, "Upgradable") || !strings.Contains(view, "[upgradable]") {
		t.Fatalf("expected Upgradable status when remote > last deployed:\n%s", view)
	}

	// 3. Deploy again at deployAfter (> remoteTime) -> automatically becomes Up to date.
	currentNow = deployAfter
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	for ev := range m.deployCh {
		next, _ = m.Update(ev)
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)
	view = m.View()
	if !strings.Contains(view, "Up to date") || !strings.Contains(view, "[up to date]") {
		t.Fatalf("expected Up to date status after newer deployment:\n%s", view)
	}

	// 4. Press 'U' to check all repos -> rime-ice (never deployed) shows updated date only, broken-repo shows check failed.
	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'U'}})
	m = next.(Model)
	m = runUpdateCmd(t, cmd, m)
	view = m.View()
	if !strings.Contains(view, "[check failed]") {
		t.Fatalf("expected [check failed] for broken-repo:\n%s", view)
	}

	// Move cursor to rime-ice (index 1): no matching deployment -> no Upgradable/Up to date in details.
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = next.(Model)
	view = m.View()
	if !strings.Contains(view, "Last Deployed:") || !strings.Contains(view, "never") {
		t.Fatalf("expected never deployed for rime-ice:\n%s", view)
	}

	// 5. Switch to Language Models tab, deploy at deployBefore, check update -> Upgradable.
	currentNow = deployBefore
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = next.(Model)
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	m = next.(Model)
	for ev := range m.deployCh {
		next, _ = m.Update(ev)
		m = next.(Model)
	}
	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = next.(Model)

	next, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = next.(Model)
	m = runUpdateCmd(t, cmd, m)
	view = m.View()
	if !strings.Contains(view, "Upgradable") || !strings.Contains(view, "[upgradable]") {
		t.Fatalf("expected Upgradable status for language model:\n%s", view)
	}
}

func TestRenderHelpHighlightsKeysAndWrapsCleanly(t *testing.T) {
	if !helpKeyStyle.GetBold() {
		t.Fatal("expected helpKeyStyle to be bold")
	}
	if helpKeyStyle.GetForeground() == helpLabelStyle.GetForeground() {
		t.Fatal("expected helpKeyStyle foreground to differ from helpLabelStyle")
	}
	if _, hasBG := helpKeyStyle.GetBackground().(lipgloss.NoColor); !hasBG {
		t.Fatalf("expected helpKeyStyle to have no background, got %T", helpKeyStyle.GetBackground())
	}

	m := NewModel(nil, config.Config{}, t.TempDir(), &stubRunner{})
	m.width = 45
	out := m.renderHelp(
		helpBinding{"↑/↓", "navigate"},
		helpBinding{"←/→/tab", "switch"},
		helpBinding{"enter", "deploy"},
		helpBinding{"u/U", "check update"},
		helpBinding{"d/del", "delete/hide"},
		helpBinding{"q", "quit"},
	)

	for i, line := range strings.Split(out, "\n") {
		if w := lipgloss.Width(line); w > m.width {
			t.Errorf("line %d exceeds width (%d > %d): %q", i+1, w, m.width, line)
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "·") || strings.HasSuffix(trimmed, "·") {
			t.Errorf("line %d has dangling separator: %q", i+1, line)
		}
	}
	for _, want := range []string{"↑/↓ navigate", "←/→/tab switch", "enter deploy", "u/U check update", "d/del delete/hide", "q quit"} {
		if !strings.Contains(out, want) {
			t.Errorf("expected intact key-label pair %q in:\n%s", want, out)
		}
	}
}
