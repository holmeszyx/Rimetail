package tui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"rimetail/internal/config"
	"rimetail/internal/deployer"
	"rimetail/internal/downloader"
)

type viewState int

const (
	viewList viewState = iota
	viewAddRepo
	viewAddModel
	viewEditTarget
	viewConfirm
	viewDeploying
	viewResult
)

type listTab int

const (
	tabSchemes listTab = iota
	tabModels
)

type deployTargetKind int

const (
	deployKindRepo deployTargetKind = iota
	deployKindModel
)

type Runner interface {
	Download(ctx context.Context, repo config.Repo, onProgress downloader.ProgressFunc) (*downloader.Result, error)
	DownloadModel(ctx context.Context, model config.LanguageModel, onProgress downloader.ProgressFunc) (*downloader.Result, error)
	CheckRepoUpdate(ctx context.Context, repo config.Repo) (*downloader.UpdateInfo, error)
	CheckModelUpdate(ctx context.Context, model config.LanguageModel) (*downloader.UpdateInfo, error)
	Deploy(opts deployer.Options) (*deployer.Result, error)
}

type DefaultRunner struct {
	Downloader *downloader.Downloader
}

func NewDefaultRunner() *DefaultRunner {
	return &DefaultRunner{Downloader: downloader.New()}
}

func (r *DefaultRunner) Download(ctx context.Context, repo config.Repo, onProgress downloader.ProgressFunc) (*downloader.Result, error) {
	return r.Downloader.Download(ctx, repo, onProgress)
}

func (r *DefaultRunner) DownloadModel(ctx context.Context, model config.LanguageModel, onProgress downloader.ProgressFunc) (*downloader.Result, error) {
	return r.Downloader.DownloadModel(ctx, model, onProgress)
}

func (r *DefaultRunner) CheckRepoUpdate(ctx context.Context, repo config.Repo) (*downloader.UpdateInfo, error) {
	return r.Downloader.CheckRepoUpdate(ctx, repo)
}

func (r *DefaultRunner) CheckModelUpdate(ctx context.Context, model config.LanguageModel) (*downloader.UpdateInfo, error) {
	return r.Downloader.CheckModelUpdate(ctx, model)
}

func (r *DefaultRunner) Deploy(opts deployer.Options) (*deployer.Result, error) {
	return deployer.Deploy(opts)
}

type deployPhase int

const (
	phaseDownloading deployPhase = iota
	phaseExtracting
	phaseBackingUp
	phaseDeploying
)

const updateCheckTimeout = 20 * time.Second

type updateCheckState struct {
	checking bool
	info     *downloader.UpdateInfo
	err      error
}

type updateCheckMsg struct {
	key  string
	name string
	info *downloader.UpdateInfo
	err  error
}

type deployEventMsg struct {
	phase       deployPhase
	stage       string
	downloaded  int64
	total       int64
	currentFile string
	filesDone   int
	filesTotal  int
	result      *deployer.Result
	download    *downloader.Result
	archiveURL  string
	branch      string
	err         error
	done        bool
}

type Model struct {
	store     *config.Store
	cfg       config.Config
	runner    Runner
	targetDir string
	now       func() time.Time

	width  int
	height int

	state       viewState
	activeTab   listTab
	cursor      int
	modelCursor int
	backup      bool // off by default

	// Add repo form inputs: 0=name, 1=url, 2=branch.
	addInputs [3]textinput.Model
	addFocus  int

	// Add language model form inputs: 0=name, 1=download url, 2=filename.
	addModelInputs [3]textinput.Model
	addModelFocus  int

	// Edit target directory input.
	targetInput textinput.Model

	// Active deploy state.
	spin        spinner.Model
	activeKind  deployTargetKind
	activeRepo  config.Repo
	activeModel config.LanguageModel
	phase       deployPhase
	deployStage string
	dlStart     time.Time
	dlBytes     int64
	dlTotal     int64
	currentFile string
	filesDone   int
	filesTotal  int
	deployCh    chan deployEventMsg
	cancelFn    context.CancelFunc

	// Result state.
	lastResult     *deployer.Result
	lastErr        error
	lastDeployedAt time.Time
	saveRecordWarn string
	cachedDownload *downloader.Result

	// Manual update check state keyed by item key.
	updateChecks map[string]updateCheckState

	// Transient feedback on list/form screens.
	statusMsg string
	errMsg    string
}

func NewModel(store *config.Store, cfg config.Config, targetDir string, runner Runner) Model {
	if runner == nil {
		runner = NewDefaultRunner()
	}

	sp := spinner.New()
	sp.Spinner = spinner.Dot

	nameIn := textinput.New()
	nameIn.Placeholder = "e.g. rime-ice"
	nameIn.CharLimit = 64
	nameIn.Width = 48

	urlIn := textinput.New()
	urlIn.Placeholder = "https://github.com/owner/repo"
	urlIn.CharLimit = 256
	urlIn.Width = 48

	branchIn := textinput.New()
	branchIn.Placeholder = "optional (auto: main / master)"
	branchIn.CharLimit = 64
	branchIn.Width = 48

	modelNameIn := textinput.New()
	modelNameIn.Placeholder = "e.g. wanxiang-pro"
	modelNameIn.CharLimit = 64
	modelNameIn.Width = 48

	modelURLIn := textinput.New()
	modelURLIn.Placeholder = "https://.../model.gram"
	modelURLIn.CharLimit = 256
	modelURLIn.Width = 48

	modelFileIn := textinput.New()
	modelFileIn.Placeholder = "optional (auto from URL)"
	modelFileIn.CharLimit = 128
	modelFileIn.Width = 48

	targetIn := textinput.New()
	targetIn.Placeholder = "/path/to/Rime"
	targetIn.CharLimit = 512
	targetIn.Width = 56

	return Model{
		store:          store,
		cfg:            cfg,
		runner:         runner,
		targetDir:      targetDir,
		now:            time.Now,
		state:          viewList,
		backup:         false,
		addInputs:      [3]textinput.Model{nameIn, urlIn, branchIn},
		addModelInputs: [3]textinput.Model{modelNameIn, modelURLIn, modelFileIn},
		targetInput:    targetIn,
		spin:           sp,
		updateChecks:   make(map[string]updateCheckState),
	}
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) repos() []config.Repo {
	return config.AllRepos(m.cfg)
}

func (m Model) models() []config.LanguageModel {
	return config.AllLanguageModels(m.cfg)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeInputs()
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			if m.cancelFn != nil {
				m.cancelFn()
			}
			m.clearCachedDownload()
			return m, tea.Quit
		}
	case spinner.TickMsg:
		if m.state == viewDeploying || (m.state == viewList && m.hasCheckingUpdates()) {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}
		return m, nil
	case deployEventMsg:
		return m.handleDeployEvent(msg)
	case updateCheckMsg:
		return m.handleUpdateCheck(msg)
	}

	switch m.state {
	case viewList:
		return m.updateList(msg)
	case viewAddRepo:
		return m.updateAddRepo(msg)
	case viewAddModel:
		return m.updateAddModel(msg)
	case viewEditTarget:
		return m.updateEditTarget(msg)
	case viewConfirm:
		return m.updateConfirm(msg)
	case viewDeploying:
		return m.updateDeploying(msg)
	case viewResult:
		return m.updateResult(msg)
	default:
		return m, nil
	}
}

func (m Model) updateList(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	switch key.String() {
	case "q":
		return m, tea.Quit
	case "tab":
		if m.activeTab == tabSchemes {
			m.activeTab = tabModels
		} else {
			m.activeTab = tabSchemes
		}
		m.errMsg = ""
		m.statusMsg = ""
	case "left", "h", "1":
		m.activeTab = tabSchemes
		m.errMsg = ""
		m.statusMsg = ""
	case "right", "l", "2":
		m.activeTab = tabModels
		m.errMsg = ""
		m.statusMsg = ""
	case "up", "k":
		if m.activeTab == tabSchemes {
			if m.cursor > 0 {
				m.cursor--
			}
		} else if m.modelCursor > 0 {
			m.modelCursor--
		}
		m.errMsg = ""
	case "down", "j":
		if m.activeTab == tabSchemes {
			if m.cursor < len(m.repos())-1 {
				m.cursor++
			}
		} else if m.modelCursor < len(m.models())-1 {
			m.modelCursor++
		}
		m.errMsg = ""
	case "u":
		return m.startCheckSelected()
	case "U":
		return m.startCheckAll()
	case "b":
		m.backup = !m.backup
		m.errMsg = ""
		m.statusMsg = ""
	case "a":
		if m.activeTab == tabSchemes {
			m.resetAddForm()
			m.state = viewAddRepo
		} else {
			m.resetAddModelForm()
			m.state = viewAddModel
		}
		return m, textinput.Blink
	case "t":
		m.targetInput.SetValue(m.targetDir)
		m.targetInput.CursorEnd()
		m.targetInput.Focus()
		m.errMsg = ""
		m.statusMsg = ""
		m.state = viewEditTarget
		return m, textinput.Blink
	case "d", "delete":
		if m.activeTab == tabSchemes {
			return m.deleteSelectedRepo()
		}
		return m.deleteSelectedModel()
	case "enter":
		if strings.TrimSpace(m.targetDir) == "" {
			m.errMsg = "RIME data folder is not set. Press 't' to configure it."
			return m, nil
		}
		if m.activeTab == tabSchemes {
			repos := m.repos()
			if len(repos) == 0 {
				return m, nil
			}
			m.activeKind = deployKindRepo
			m.activeRepo = repos[m.cursor]
		} else {
			models := m.models()
			if len(models) == 0 {
				return m, nil
			}
			m.activeKind = deployKindModel
			m.activeModel = models[m.modelCursor]
		}
		m.errMsg = ""
		m.statusMsg = ""
		m.state = viewConfirm
	}
	return m, nil
}

func (m Model) deleteSelectedRepo() (tea.Model, tea.Cmd) {
	repos := m.repos()
	if len(repos) == 0 {
		return m, nil
	}
	selected := repos[m.cursor]
	nextCfg := cloneConfig(m.cfg)
	res, err := config.RemoveRepo(&nextCfg, selected.Name)
	if err != nil {
		m.errMsg = err.Error()
		m.statusMsg = ""
		return m, nil
	}
	if m.store != nil {
		if err := m.store.Save(nextCfg); err != nil {
			m.errMsg = fmt.Sprintf("Failed to save config: %v", err)
			return m, nil
		}
	}
	m.cfg = nextCfg
	if n := len(m.repos()); m.cursor >= n {
		m.cursor = max(n-1, 0)
	}
	m.errMsg = ""
	switch {
	case res.HiddenBuiltin && res.RestoredBuiltins:
		m.statusMsg = "All repos in this category were hidden; restored builtin repos."
	case res.HiddenBuiltin:
		m.statusMsg = fmt.Sprintf("Hidden builtin repo %q.", selected.Name)
	case res.RestoredBuiltins:
		m.statusMsg = fmt.Sprintf("Removed custom repo %q. Restored builtin repos.", selected.Name)
	default:
		m.statusMsg = fmt.Sprintf("Removed custom repo %q.", selected.Name)
	}
	return m, nil
}

func (m Model) deleteSelectedModel() (tea.Model, tea.Cmd) {
	models := m.models()
	if len(models) == 0 {
		return m, nil
	}
	selected := models[m.modelCursor]
	nextCfg := cloneConfig(m.cfg)
	res, err := config.RemoveLanguageModel(&nextCfg, selected.Name)
	if err != nil {
		m.errMsg = err.Error()
		m.statusMsg = ""
		return m, nil
	}
	if m.store != nil {
		if err := m.store.Save(nextCfg); err != nil {
			m.errMsg = fmt.Sprintf("Failed to save config: %v", err)
			return m, nil
		}
	}
	m.cfg = nextCfg
	if n := len(m.models()); m.modelCursor >= n {
		m.modelCursor = max(n-1, 0)
	}
	m.errMsg = ""
	switch {
	case res.HiddenBuiltin && res.RestoredBuiltins:
		m.statusMsg = "All language models in this category were hidden; restored builtin language models."
	case res.HiddenBuiltin:
		m.statusMsg = fmt.Sprintf("Hidden builtin language model %q.", selected.Name)
	case res.RestoredBuiltins:
		m.statusMsg = fmt.Sprintf("Removed custom language model %q. Restored builtin language models.", selected.Name)
	default:
		m.statusMsg = fmt.Sprintf("Removed custom language model %q.", selected.Name)
	}
	return m, nil
}

func (m *Model) resetAddForm() {
	for i := range m.addInputs {
		m.addInputs[i].SetValue("")
		m.addInputs[i].Blur()
	}
	m.addFocus = 0
	m.addInputs[0].Focus()
	m.errMsg = ""
	m.statusMsg = ""
}

func (m Model) updateAddRepo(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if ok {
		switch key.String() {
		case "esc":
			m.errMsg = ""
			m.state = viewList
			return m, nil
		case "tab", "down":
			m.addInputs[m.addFocus].Blur()
			m.addFocus = (m.addFocus + 1) % len(m.addInputs)
			m.addInputs[m.addFocus].Focus()
			return m, nil
		case "shift+tab", "up":
			m.addInputs[m.addFocus].Blur()
			m.addFocus = (m.addFocus + len(m.addInputs) - 1) % len(m.addInputs)
			m.addInputs[m.addFocus].Focus()
			return m, nil
		case "enter":
			if m.addFocus < len(m.addInputs)-1 {
				m.addInputs[m.addFocus].Blur()
				m.addFocus++
				m.addInputs[m.addFocus].Focus()
				return m, nil
			}
			return m.submitAddRepo()
		case "ctrl+s":
			return m.submitAddRepo()
		}
	}

	var cmd tea.Cmd
	m.addInputs[m.addFocus], cmd = m.addInputs[m.addFocus].Update(msg)
	return m, cmd
}

func (m Model) submitAddRepo() (tea.Model, tea.Cmd) {
	repo := config.Repo{
		Name:   m.addInputs[0].Value(),
		URL:    m.addInputs[1].Value(),
		Branch: m.addInputs[2].Value(),
	}
	nextCfg := cloneConfig(m.cfg)
	if err := config.AddCustomRepo(&nextCfg, repo); err != nil {
		m.errMsg = err.Error()
		return m, nil
	}
	if m.store != nil {
		if err := m.store.Save(nextCfg); err != nil {
			m.errMsg = fmt.Sprintf("Failed to save config: %v", err)
			return m, nil
		}
	}
	m.cfg = nextCfg
	m.cursor = len(m.repos()) - 1
	m.errMsg = ""
	m.statusMsg = fmt.Sprintf("Added custom repo %q.", strings.TrimSpace(repo.Name))
	m.state = viewList
	return m, nil
}

func (m *Model) resetAddModelForm() {
	for i := range m.addModelInputs {
		m.addModelInputs[i].SetValue("")
		m.addModelInputs[i].Blur()
	}
	m.addModelFocus = 0
	m.addModelInputs[0].Focus()
	m.errMsg = ""
	m.statusMsg = ""
}

func (m Model) updateAddModel(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if ok {
		switch key.String() {
		case "esc":
			m.errMsg = ""
			m.state = viewList
			return m, nil
		case "tab", "down":
			m.addModelInputs[m.addModelFocus].Blur()
			m.addModelFocus = (m.addModelFocus + 1) % len(m.addModelInputs)
			m.addModelInputs[m.addModelFocus].Focus()
			return m, nil
		case "shift+tab", "up":
			m.addModelInputs[m.addModelFocus].Blur()
			m.addModelFocus = (m.addModelFocus + len(m.addModelInputs) - 1) % len(m.addModelInputs)
			m.addModelInputs[m.addModelFocus].Focus()
			return m, nil
		case "enter":
			if m.addModelFocus < len(m.addModelInputs)-1 {
				m.addModelInputs[m.addModelFocus].Blur()
				m.addModelFocus++
				m.addModelInputs[m.addModelFocus].Focus()
				return m, nil
			}
			return m.submitAddModel()
		case "ctrl+s":
			return m.submitAddModel()
		}
	}

	var cmd tea.Cmd
	m.addModelInputs[m.addModelFocus], cmd = m.addModelInputs[m.addModelFocus].Update(msg)
	return m, cmd
}

func (m Model) submitAddModel() (tea.Model, tea.Cmd) {
	model := config.LanguageModel{
		Name:        m.addModelInputs[0].Value(),
		DownloadURL: m.addModelInputs[1].Value(),
		Filename:    m.addModelInputs[2].Value(),
	}
	nextCfg := cloneConfig(m.cfg)
	if err := config.AddCustomLanguageModel(&nextCfg, model); err != nil {
		m.errMsg = err.Error()
		return m, nil
	}
	if m.store != nil {
		if err := m.store.Save(nextCfg); err != nil {
			m.errMsg = fmt.Sprintf("Failed to save config: %v", err)
			return m, nil
		}
	}
	m.cfg = nextCfg
	m.modelCursor = len(m.models()) - 1
	m.errMsg = ""
	m.statusMsg = fmt.Sprintf("Added custom language model %q.", strings.TrimSpace(model.Name))
	m.state = viewList
	return m, nil
}

func (m Model) updateEditTarget(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if ok {
		switch key.String() {
		case "esc":
			m.errMsg = ""
			m.state = viewList
			return m, nil
		case "enter":
			dir := strings.TrimSpace(m.targetInput.Value())
			if dir == "" {
				m.errMsg = "Target RIME data folder cannot be empty."
				return m, nil
			}
			nextCfg := cloneConfig(m.cfg)
			nextCfg.RimeDataDir = dir
			if m.store != nil {
				if err := m.store.Save(nextCfg); err != nil {
					m.errMsg = fmt.Sprintf("Failed to save config: %v", err)
					return m, nil
				}
			}
			m.cfg = nextCfg
			m.targetDir = dir
			m.errMsg = ""
			m.statusMsg = "Updated RIME data folder."
			m.state = viewList
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.targetInput, cmd = m.targetInput.Update(msg)
	return m, cmd
}

func (m Model) updateConfirm(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	switch key.String() {
	case "esc", "n":
		m.state = viewList
		return m, nil
	case "b":
		m.backup = !m.backup
		return m, nil
	case "enter", "y":
		m.clearCachedDownload()
		return m.startDeploy()
	}
	return m, nil
}

func (m *Model) clearCachedDownload() {
	if m.cachedDownload != nil {
		if m.cachedDownload.Cleanup != nil {
			m.cachedDownload.Cleanup()
		}
		m.cachedDownload = nil
	}
}

func (m Model) startDeploy() (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan deployEventMsg, 16)

	cached := m.cachedDownload
	m.cachedDownload = nil

	m.state = viewDeploying
	itemName := m.activeRepo.Name
	deployStageLabel := "Deploying scheme files..."
	if m.activeKind == deployKindModel {
		itemName = m.activeModel.Name
		deployStageLabel = "Deploying language model..."
	}
	if cached != nil {
		if m.backup {
			m.phase = phaseBackingUp
			m.deployStage = "Backing up RIME folder..."
		} else {
			m.phase = phaseDeploying
			m.deployStage = deployStageLabel
		}
		m.dlBytes = cached.Bytes
		m.dlTotal = cached.Bytes
	} else {
		m.phase = phaseDownloading
		m.deployStage = fmt.Sprintf("Downloading %s...", itemName)
		m.dlBytes = 0
		m.dlTotal = 0
	}
	m.dlStart = time.Now()
	m.currentFile = ""
	m.filesDone = 0
	m.filesTotal = 0
	m.lastResult = nil
	m.lastErr = nil
	m.lastDeployedAt = time.Time{}
	m.saveRecordWarn = ""
	m.deployCh = ch
	m.cancelFn = cancel

	kind := m.activeKind
	repo := m.activeRepo
	model := m.activeModel
	targetDir := m.targetDir
	backup := m.backup
	runner := m.runner

	go func() {
		defer close(ch)

		sendProgress := func(ev deployEventMsg) {
			select {
			case ch <- ev:
			default:
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- ev:
				default:
				}
			}
		}
		sendFinal := func(ev deployEventMsg) {
			for {
				select {
				case ch <- ev:
					return
				default:
					// Drop stale progress events so terminal status never deadlocks.
					select {
					case <-ch:
					default:
					}
				}
			}
		}

		onDownloadProgress := func(p downloader.Progress) {
			phase := phaseDownloading
			stage := fmt.Sprintf("Downloading %s...", itemName)
			if p.Stage == downloader.StageExtracting {
				phase = phaseExtracting
				stage = "Extracting archive..."
			}
			sendProgress(deployEventMsg{
				phase:      phase,
				stage:      stage,
				downloaded: p.Downloaded,
				total:      p.Total,
			})
		}

		dlRes := cached
		if dlRes == nil {
			var err error
			if kind == deployKindModel {
				dlRes, err = runner.DownloadModel(ctx, model, onDownloadProgress)
			} else {
				dlRes, err = runner.Download(ctx, repo, onDownloadProgress)
			}
			if err != nil {
				sendFinal(deployEventMsg{err: err, done: true})
				return
			}
		}

		cleanupDownload := func() {
			if dlRes != nil && dlRes.Cleanup != nil {
				dlRes.Cleanup()
			}
		}

		if err := ctx.Err(); err != nil {
			cleanupDownload()
			sendFinal(deployEventMsg{err: err, done: true})
			return
		}

		if backup {
			sendProgress(deployEventMsg{
				phase:      phaseBackingUp,
				stage:      "Backing up RIME folder...",
				downloaded: dlRes.Bytes,
				total:      dlRes.Bytes,
			})
		} else {
			sendProgress(deployEventMsg{
				phase:      phaseDeploying,
				stage:      deployStageLabel,
				downloaded: dlRes.Bytes,
				total:      dlRes.Bytes,
			})
		}

		depRes, err := runner.Deploy(deployer.Options{
			SourceDir: dlRes.Dir,
			TargetDir: targetDir,
			Backup:    backup,
			OnProgress: func(p deployer.Progress) {
				sendProgress(deployEventMsg{
					phase:       phaseDeploying,
					stage:       deployStageLabel,
					currentFile: p.CurrentFile,
					filesDone:   p.Done,
					filesTotal:  p.Total,
				})
			},
		})
		if err != nil {
			if ctx.Err() != nil {
				cleanupDownload()
				sendFinal(deployEventMsg{err: err, done: true})
				return
			}
			sendFinal(deployEventMsg{err: err, download: dlRes, done: true})
			return
		}

		archiveURL := dlRes.ArchiveURL
		branch := dlRes.Branch
		cleanupDownload()
		sendFinal(deployEventMsg{
			result:     depRes,
			archiveURL: archiveURL,
			branch:     branch,
			done:       true,
		})
	}()

	return m, tea.Batch(m.spin.Tick, waitForDeployEvent(ch))
}

func waitForDeployEvent(ch <-chan deployEventMsg) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return deployEventMsg{done: true}
		}
		return ev
	}
}

func (m Model) handleDeployEvent(ev deployEventMsg) (tea.Model, tea.Cmd) {
	if ev.stage != "" {
		m.phase = ev.phase
		m.deployStage = ev.stage
	}
	if ev.downloaded > 0 {
		m.dlBytes = ev.downloaded
	}
	if ev.total > 0 {
		m.dlTotal = ev.total
	}
	if ev.currentFile != "" {
		m.currentFile = ev.currentFile
	}
	if ev.filesTotal > 0 {
		m.filesDone = ev.filesDone
		m.filesTotal = ev.filesTotal
	}

	if ev.done {
		if m.cancelFn != nil {
			m.cancelFn()
			m.cancelFn = nil
		}
		m.deployCh = nil
		m.lastResult = ev.result
		m.lastErr = ev.err
		m.cachedDownload = ev.download
		if ev.err == nil {
			m.recordDeployment(ev)
		}
		m.state = viewResult
		return m, nil
	}

	if m.deployCh != nil {
		return m, waitForDeployEvent(m.deployCh)
	}
	return m, nil
}

func (m Model) updateDeploying(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}
	if key.String() == "esc" && m.cancelFn != nil {
		m.cancelFn()
	}
	return m, nil
}

func (m Model) updateResult(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := msg.(tea.KeyMsg)
	if !ok {
		return m, nil
	}

	switch key.String() {
	case "r":
		if m.lastErr != nil {
			return m.startDeploy()
		}
	case "enter", "esc":
		m.clearCachedDownload()
		m.state = viewList
		return m, nil
	case "q":
		m.clearCachedDownload()
		return m, tea.Quit
	}
	return m, nil
}

func (m *Model) resizeInputs() {
	if m.width <= 0 {
		return
	}
	addWidth := min(max(m.width-14, 1), 64)
	for i := range m.addInputs {
		m.addInputs[i].Width = addWidth
	}
	for i := range m.addModelInputs {
		m.addModelInputs[i].Width = addWidth
	}
	m.targetInput.Width = min(max(m.width-6, 1), 72)
}

func cloneConfig(cfg config.Config) config.Config {
	cloned := cfg
	if len(cfg.CustomRepos) > 0 {
		cloned.CustomRepos = make([]config.Repo, len(cfg.CustomRepos))
		copy(cloned.CustomRepos, cfg.CustomRepos)
	}
	if len(cfg.CustomModels) > 0 {
		cloned.CustomModels = make([]config.LanguageModel, len(cfg.CustomModels))
		copy(cloned.CustomModels, cfg.CustomModels)
	}
	if len(cfg.HiddenBuiltinRepos) > 0 {
		cloned.HiddenBuiltinRepos = make([]string, len(cfg.HiddenBuiltinRepos))
		copy(cloned.HiddenBuiltinRepos, cfg.HiddenBuiltinRepos)
	}
	if len(cfg.HiddenBuiltinModels) > 0 {
		cloned.HiddenBuiltinModels = make([]string, len(cfg.HiddenBuiltinModels))
		copy(cloned.HiddenBuiltinModels, cfg.HiddenBuiltinModels)
	}
	if len(cfg.Deployments) > 0 {
		cloned.Deployments = make([]config.DeploymentRecord, len(cfg.Deployments))
		copy(cloned.Deployments, cfg.Deployments)
	}
	return cloned
}

func (m Model) nowTime() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now()
}

func (m Model) hasCheckingUpdates() bool {
	for _, st := range m.updateChecks {
		if st.checking {
			return true
		}
	}
	return false
}

func (m *Model) ensureUpdateChecks() {
	if m.updateChecks == nil {
		m.updateChecks = make(map[string]updateCheckState)
	}
}

func (m Model) startCheckSelected() (tea.Model, tea.Cmd) {
	m.ensureUpdateChecks()
	m.errMsg = ""
	m.statusMsg = ""

	alreadySpinning := m.hasCheckingUpdates()
	if m.activeTab == tabSchemes {
		repos := m.repos()
		if len(repos) == 0 || m.cursor >= len(repos) {
			return m, nil
		}
		repo := repos[m.cursor]
		key := repoCheckKey(repo)
		if m.updateChecks[key].checking {
			return m, nil
		}
		m.updateChecks[key] = updateCheckState{checking: true}
		cmd := checkRepoUpdateCmd(m.runner, key, repo)
		if !alreadySpinning {
			return m, tea.Batch(m.spin.Tick, cmd)
		}
		return m, cmd
	}

	models := m.models()
	if len(models) == 0 || m.modelCursor >= len(models) {
		return m, nil
	}
	model := models[m.modelCursor]
	key := modelCheckKey(model)
	if m.updateChecks[key].checking {
		return m, nil
	}
	m.updateChecks[key] = updateCheckState{checking: true}
	cmd := checkModelUpdateCmd(m.runner, key, model)
	if !alreadySpinning {
		return m, tea.Batch(m.spin.Tick, cmd)
	}
	return m, cmd
}

func (m Model) startCheckAll() (tea.Model, tea.Cmd) {
	m.ensureUpdateChecks()
	m.errMsg = ""
	m.statusMsg = ""

	alreadySpinning := m.hasCheckingUpdates()
	var cmds []tea.Cmd

	if m.activeTab == tabSchemes {
		for _, repo := range m.repos() {
			key := repoCheckKey(repo)
			if m.updateChecks[key].checking {
				continue
			}
			m.updateChecks[key] = updateCheckState{checking: true}
			cmds = append(cmds, checkRepoUpdateCmd(m.runner, key, repo))
		}
	} else {
		for _, model := range m.models() {
			key := modelCheckKey(model)
			if m.updateChecks[key].checking {
				continue
			}
			m.updateChecks[key] = updateCheckState{checking: true}
			cmds = append(cmds, checkModelUpdateCmd(m.runner, key, model))
		}
	}

	if len(cmds) == 0 {
		return m, nil
	}
	if !alreadySpinning {
		cmds = append(cmds, m.spin.Tick)
	}
	return m, tea.Batch(cmds...)
}

func (m Model) handleUpdateCheck(msg updateCheckMsg) (tea.Model, tea.Cmd) {
	m.ensureUpdateChecks()
	m.updateChecks[msg.key] = updateCheckState{
		checking: false,
		info:     msg.info,
		err:      msg.err,
	}
	if !m.hasCheckingUpdates() {
		if msg.err != nil {
			m.statusMsg = ""
		} else {
			m.statusMsg = fmt.Sprintf("Checked update for %q.", msg.name)
		}
	}
	return m, nil
}

func (m *Model) recordDeployment(ev deployEventMsg) {
	deployedAt := m.nowTime()
	m.lastDeployedAt = deployedAt

	var filesDeployed int
	var backupDir string
	if ev.result != nil {
		filesDeployed = ev.result.DeployedFiles
		backupDir = ev.result.BackupDir
	}

	var rec config.DeploymentRecord
	if m.activeKind == deployKindModel {
		rec = config.DeploymentRecord{
			Kind:          config.DeployKindModel,
			Name:          m.activeModel.Name,
			URL:           m.activeModel.DownloadURL,
			TargetDir:     m.targetDir,
			ArchiveURL:    ev.archiveURL,
			DeployedAt:    deployedAt,
			FilesDeployed: filesDeployed,
			BackupDir:     backupDir,
		}
	} else {
		branch := strings.TrimSpace(ev.branch)
		if branch == "" {
			branch = strings.TrimSpace(m.activeRepo.Branch)
		}
		rec = config.DeploymentRecord{
			Kind:          config.DeployKindRepo,
			Name:          m.activeRepo.Name,
			URL:           m.activeRepo.URL,
			Branch:        branch,
			TargetDir:     m.targetDir,
			ArchiveURL:    ev.archiveURL,
			DeployedAt:    deployedAt,
			FilesDeployed: filesDeployed,
			BackupDir:     backupDir,
		}
	}

	nextCfg := cloneConfig(m.cfg)
	config.RecordDeployment(&nextCfg, rec)
	m.cfg = nextCfg
	if m.store != nil {
		if err := m.store.Save(nextCfg); err != nil {
			m.saveRecordWarn = fmt.Sprintf("Deployment succeeded, but failed to save deployment record: %v", err)
		}
	}
}

func checkRepoUpdateCmd(runner Runner, key string, repo config.Repo) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		info, err := runner.CheckRepoUpdate(ctx, repo)
		return updateCheckMsg{
			key:  key,
			name: repo.Name,
			info: info,
			err:  err,
		}
	}
}

func checkModelUpdateCmd(runner Runner, key string, model config.LanguageModel) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), updateCheckTimeout)
		defer cancel()
		info, err := runner.CheckModelUpdate(ctx, model)
		return updateCheckMsg{
			key:  key,
			name: model.Name,
			info: info,
			err:  err,
		}
	}
}

func repoCheckKey(repo config.Repo) string {
	urlNorm := strings.ToLower(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(repo.URL), "/"), ".git"))
	branchNorm := strings.TrimSpace(repo.Branch)
	return "repo:" + urlNorm + "#" + branchNorm
}

func modelCheckKey(model config.LanguageModel) string {
	urlNorm := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(model.DownloadURL), "/"))
	return "model:" + urlNorm
}

func targetDirExists(dir string) bool {
	if dir == "" {
		return false
	}
	info, err := os.Stat(dir)
	if err != nil {
		return false
	}
	return info.IsDir()
}
