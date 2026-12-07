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
	viewEditTarget
	viewConfirm
	viewDeploying
	viewResult
)

type Runner interface {
	Download(ctx context.Context, repo config.Repo, onProgress downloader.ProgressFunc) (*downloader.Result, error)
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

type deployEventMsg struct {
	phase       deployPhase
	stage       string
	downloaded  int64
	total       int64
	currentFile string
	filesDone   int
	filesTotal  int
	result      *deployer.Result
	err         error
	done        bool
}

type Model struct {
	store     *config.Store
	cfg       config.Config
	runner    Runner
	targetDir string

	width  int
	height int

	state  viewState
	cursor int
	backup bool // off by default

	// Add repo form inputs: 0=name, 1=url, 2=branch.
	addInputs [3]textinput.Model
	addFocus  int

	// Edit target directory input.
	targetInput textinput.Model

	// Active deploy state.
	spin        spinner.Model
	activeRepo  config.Repo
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
	lastResult *deployer.Result
	lastErr    error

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

	targetIn := textinput.New()
	targetIn.Placeholder = "/path/to/Rime"
	targetIn.CharLimit = 512
	targetIn.Width = 56

	return Model{
		store:       store,
		cfg:         cfg,
		runner:      runner,
		targetDir:   targetDir,
		state:       viewList,
		backup:      false,
		addInputs:   [3]textinput.Model{nameIn, urlIn, branchIn},
		targetInput: targetIn,
		spin:        sp,
	}
}

func (m Model) Init() tea.Cmd {
	return nil
}

func (m Model) repos() []config.Repo {
	return config.AllRepos(m.cfg)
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
			return m, tea.Quit
		}
	case spinner.TickMsg:
		if m.state == viewDeploying {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}
		return m, nil
	case deployEventMsg:
		return m.handleDeployEvent(msg)
	}

	switch m.state {
	case viewList:
		return m.updateList(msg)
	case viewAddRepo:
		return m.updateAddRepo(msg)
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

	repos := m.repos()
	switch key.String() {
	case "q":
		return m, tea.Quit
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
		m.errMsg = ""
	case "down", "j":
		if m.cursor < len(repos)-1 {
			m.cursor++
		}
		m.errMsg = ""
	case "b":
		m.backup = !m.backup
		m.errMsg = ""
		m.statusMsg = ""
	case "a":
		m.resetAddForm()
		m.state = viewAddRepo
		return m, textinput.Blink
	case "t":
		m.targetInput.SetValue(m.targetDir)
		m.targetInput.CursorEnd()
		m.targetInput.Focus()
		m.errMsg = ""
		m.statusMsg = ""
		m.state = viewEditTarget
		return m, textinput.Blink
	case "d":
		if len(repos) == 0 {
			return m, nil
		}
		selected := repos[m.cursor]
		if selected.Builtin {
			m.errMsg = fmt.Sprintf("Cannot delete builtin repo %q.", selected.Name)
			m.statusMsg = ""
			return m, nil
		}
		nextCfg := cloneConfig(m.cfg)
		if err := config.RemoveCustomRepo(&nextCfg, selected.Name); err != nil {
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
		if m.cursor >= len(m.repos()) && m.cursor > 0 {
			m.cursor--
		}
		m.errMsg = ""
		m.statusMsg = fmt.Sprintf("Removed custom repo %q.", selected.Name)
	case "enter":
		if len(repos) == 0 {
			return m, nil
		}
		if strings.TrimSpace(m.targetDir) == "" {
			m.errMsg = "RIME data folder is not set. Press 't' to configure it."
			return m, nil
		}
		m.activeRepo = repos[m.cursor]
		m.errMsg = ""
		m.statusMsg = ""
		m.state = viewConfirm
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
		return m.startDeploy()
	}
	return m, nil
}

func (m Model) startDeploy() (tea.Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan deployEventMsg, 16)

	m.state = viewDeploying
	m.phase = phaseDownloading
	m.deployStage = fmt.Sprintf("Downloading %s...", m.activeRepo.Name)
	m.dlStart = time.Now()
	m.dlBytes = 0
	m.dlTotal = 0
	m.currentFile = ""
	m.filesDone = 0
	m.filesTotal = 0
	m.lastResult = nil
	m.lastErr = nil
	m.deployCh = ch
	m.cancelFn = cancel

	repo := m.activeRepo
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

		dlRes, err := runner.Download(ctx, repo, func(p downloader.Progress) {
			phase := phaseDownloading
			stage := fmt.Sprintf("Downloading %s...", repo.Name)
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
		})
		if err != nil {
			sendFinal(deployEventMsg{err: err, done: true})
			return
		}
		if dlRes.Cleanup != nil {
			defer dlRes.Cleanup()
		}

		if err := ctx.Err(); err != nil {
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
				stage:      "Deploying scheme files...",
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
					stage:       "Deploying scheme files...",
					currentFile: p.CurrentFile,
					filesDone:   p.Done,
					filesTotal:  p.Total,
				})
			},
		})
		if err != nil {
			sendFinal(deployEventMsg{err: err, done: true})
			return
		}

		sendFinal(deployEventMsg{
			result: depRes,
			done:   true,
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
	case "enter", "esc":
		m.state = viewList
		return m, nil
	case "q":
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
	m.targetInput.Width = min(max(m.width-6, 1), 72)
}

func cloneConfig(cfg config.Config) config.Config {
	cloned := cfg
	if len(cfg.CustomRepos) > 0 {
		cloned.CustomRepos = make([]config.Repo, len(cfg.CustomRepos))
		copy(cloned.CustomRepos, cfg.CustomRepos)
	}
	return cloned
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
