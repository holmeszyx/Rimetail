package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"rimetail/internal/config"
	"rimetail/internal/downloader"
)

type upgradeStatus int

const (
	upgradeUnknown upgradeStatus = iota
	upgradeAvailable
	upgradeUpToDate
)

func compareUpdateStatus(info *downloader.UpdateInfo, rec *config.DeploymentRecord) upgradeStatus {
	if info == nil || info.UpdatedAt.IsZero() || rec == nil || rec.DeployedAt.IsZero() {
		return upgradeUnknown
	}
	if info.UpdatedAt.After(rec.DeployedAt) {
		return upgradeAvailable
	}
	return upgradeUpToDate
}

func (m Model) View() string {
	var b strings.Builder
	b.WriteString(m.renderLine(titleStyle, "rimetail · RIME Scheme & Model Deployer"))
	b.WriteString("\n")

	switch m.state {
	case viewList:
		b.WriteString(m.viewList())
	case viewAddRepo:
		b.WriteString(m.viewAddRepo())
	case viewAddModel:
		b.WriteString(m.viewAddModel())
	case viewEditTarget:
		b.WriteString(m.viewEditTarget())
	case viewConfirm:
		b.WriteString(m.viewConfirm())
	case viewDeploying:
		b.WriteString(m.viewDeploying())
	case viewResult:
		b.WriteString(m.viewResult())
	}

	return b.String()
}

func (m Model) renderLine(style lipgloss.Style, s string) string {
	if m.width > 0 {
		return style.Width(m.width).Render(s)
	}
	return style.Render(s)
}

func (m Model) renderBox(s string) string {
	if m.width > 0 {
		inner := max(m.width-boxStyle.GetHorizontalBorderSize(), 1)
		return boxStyle.Width(inner).Render(s)
	}
	return boxStyle.Render(s)
}

type helpBinding struct {
	key   string
	label string
}

func (m Model) renderHelp(bindings ...helpBinding) string {
	if len(bindings) == 0 {
		return ""
	}

	rendered := make([]string, len(bindings))
	widths := make([]int, len(bindings))
	for i, b := range bindings {
		item := helpKeyStyle.Render(b.key) + " " + helpLabelStyle.Render(b.label)
		rendered[i] = item
		widths[i] = lipgloss.Width(item)
	}

	sep := helpSepStyle.Render(" · ")
	sepW := lipgloss.Width(sep)

	if m.width <= 0 {
		return helpStyle.Render(strings.Join(rendered, sep))
	}

	var lines []string
	var cur strings.Builder
	curW := 0

	for i, item := range rendered {
		w := widths[i]
		if curW == 0 {
			cur.WriteString(item)
			curW = w
			continue
		}
		if curW+sepW+w <= m.width {
			cur.WriteString(sep)
			cur.WriteString(item)
			curW += sepW + w
			continue
		}
		lines = append(lines, cur.String())
		cur.Reset()
		cur.WriteString(item)
		curW = w
	}
	if curW > 0 {
		lines = append(lines, cur.String())
	}

	return helpStyle.Width(m.width).Render(strings.Join(lines, "\n"))
}

func (m Model) viewList() string {
	var b strings.Builder

	targetInfo := m.targetDir
	if targetInfo == "" {
		targetInfo = warnStyle.Render("(not configured)")
	} else if !targetDirExists(targetInfo) {
		targetInfo = fmt.Sprintf("%s %s", valueStyle.Render(targetInfo), subtitleStyle.Render("(will be created)"))
	} else {
		targetInfo = valueStyle.Render(targetInfo)
	}

	backupText := subtitleStyle.Render("[ ] OFF")
	if m.backup {
		backupText = okStyle.Render("[x] ON")
	}

	infoBox := fmt.Sprintf(
		"%s %s\n%s %s",
		labelStyle.Render("RIME Data Dir:"), targetInfo,
		labelStyle.Render("Backup:       "), backupText,
	)
	b.WriteString(m.renderBox(infoBox))
	b.WriteString("\n")

	schemesTab := inactiveTabStyle.Render("Scheme Repositories")
	modelsTab := inactiveTabStyle.Render("Language Models")
	if m.activeTab == tabSchemes {
		schemesTab = activeTabStyle.Render("Scheme Repositories")
	} else {
		modelsTab = activeTabStyle.Render("Language Models")
	}
	b.WriteString(m.renderLine(lipgloss.NewStyle(), schemesTab+" "+modelsTab))
	b.WriteString("\n\n")

	if m.activeTab == tabSchemes {
		repos := m.repos()
		for i, repo := range repos {
			badgeText := "[custom]"
			badge := customBadgeStyle.Render(badgeText)
			if repo.Builtin {
				badgeText = "[builtin]"
				badge = builtinBadgeStyle.Render(badgeText)
			}

			branch := ""
			if repo.Branch != "" {
				branch = fmt.Sprintf(" (%s)", repo.Branch)
			}

			check := m.updateChecks[repoCheckKey(repo)]
			lastDeploy := config.LastRepoDeployment(m.cfg, repo, m.targetDir)
			plainStatus, styledStatus := formatRowUpdateTag(check, lastDeploy)

			if i == m.cursor {
				plain := fmt.Sprintf("> %s %s %s%s%s", repo.Name, badgeText, repo.URL, branch, plainStatus)
				b.WriteString(m.renderLine(selectedRowStyle, plain))
			} else {
				line := fmt.Sprintf("  %s %s %s%s%s", repo.Name, badge, urlStyle.Render(repo.URL), subtitleStyle.Render(branch), styledStatus)
				b.WriteString(m.renderLine(normalRowStyle, line))
			}
			b.WriteString("\n")
		}
	} else {
		models := m.models()
		for i, model := range models {
			badgeText := "[custom]"
			badge := customBadgeStyle.Render(badgeText)
			if model.Builtin {
				badgeText = "[builtin]"
				badge = builtinBadgeStyle.Render(badgeText)
			}

			displayURL := model.SourceURL
			if displayURL == "" {
				displayURL = model.DownloadURL
			}
			fileTag := ""
			if fn := model.TargetFilename(); fn != "" {
				fileTag = fmt.Sprintf(" (%s)", fn)
			}

			check := m.updateChecks[modelCheckKey(model)]
			lastDeploy := config.LastModelDeployment(m.cfg, model, m.targetDir)
			plainStatus, styledStatus := formatRowUpdateTag(check, lastDeploy)

			if i == m.modelCursor {
				plain := fmt.Sprintf("> %s %s %s%s%s", model.Name, badgeText, displayURL, fileTag, plainStatus)
				b.WriteString(m.renderLine(selectedRowStyle, plain))
			} else {
				line := fmt.Sprintf("  %s %s %s%s%s", model.Name, badge, urlStyle.Render(displayURL), subtitleStyle.Render(fileTag), styledStatus)
				b.WriteString(m.renderLine(normalRowStyle, line))
			}
			b.WriteString("\n")
		}
	}

	if details := m.renderSelectedDetails(); details != "" {
		b.WriteString("\n")
		b.WriteString(m.renderBox(details))
		b.WriteString("\n")
	}

	if m.errMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.renderLine(errStyle, "Error: "+m.errMsg))
		b.WriteString("\n")
	} else if m.statusMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.renderLine(okStyle, m.statusMsg))
		b.WriteString("\n")
	}

	b.WriteString(m.renderHelp(
		helpBinding{"↑/↓", "navigate"},
		helpBinding{"←/→/tab", "switch"},
		helpBinding{"enter", "deploy"},
		helpBinding{"u/U", "check update"},
		helpBinding{"b", "backup"},
		helpBinding{"a", "add"},
		helpBinding{"d/del", "delete/hide"},
		helpBinding{"t", "RIME dir"},
		helpBinding{"q", "quit"},
	))
	b.WriteString("\n")
	return b.String()
}

func (m Model) renderSelectedDetails() string {
	var (
		lastDeploy *config.DeploymentRecord
		check      updateCheckState
		itemBranch string
		isRepo     bool
	)

	if m.activeTab == tabSchemes {
		repos := m.repos()
		if len(repos) == 0 || m.cursor >= len(repos) {
			return ""
		}
		repo := repos[m.cursor]
		lastDeploy = config.LastRepoDeployment(m.cfg, repo, m.targetDir)
		check = m.updateChecks[repoCheckKey(repo)]
		itemBranch = strings.TrimSpace(repo.Branch)
		isRepo = true
	} else {
		models := m.models()
		if len(models) == 0 || m.modelCursor >= len(models) {
			return ""
		}
		model := models[m.modelCursor]
		lastDeploy = config.LastModelDeployment(m.cfg, model, m.targetDir)
		check = m.updateChecks[modelCheckKey(model)]
	}

	lastDeployText := subtitleStyle.Render("never")
	if lastDeploy != nil {
		lastDeployText = valueStyle.Render(formatDeploymentSummary(lastDeploy, isRepo))
	}

	remoteText := subtitleStyle.Render("not checked (press 'u' to check)")
	switch {
	case check.checking:
		remoteText = fmt.Sprintf("%s %s", m.spin.View(), subtitleStyle.Render("Checking..."))
	case check.err != nil:
		remoteText = errStyle.Render("check failed: " + check.err.Error())
	case check.info != nil:
		remoteText = formatRemoteUpdateValue(check.info, lastDeploy, itemBranch)
	}

	return fmt.Sprintf(
		"%s %s\n%s %s",
		labelStyle.Render("Last Deployed:"), lastDeployText,
		labelStyle.Render("Remote Update:"), remoteText,
	)
}

func formatRowUpdateTag(check updateCheckState, lastDeploy *config.DeploymentRecord) (plain string, styled string) {
	switch {
	case check.checking:
		tag := "[checking...]"
		return " " + tag, " " + subtitleStyle.Render(tag)
	case check.err != nil:
		tag := "[check failed]"
		return " " + tag, " " + errStyle.Render(tag)
	case check.info != nil:
		switch compareUpdateStatus(check.info, lastDeploy) {
		case upgradeAvailable:
			tag := "[upgradable]"
			return " " + tag, " " + warnStyle.Render(tag)
		case upgradeUpToDate:
			tag := "[up to date]"
			return " " + tag, " " + okStyle.Render(tag)
		default:
			tag := fmt.Sprintf("[updated %s]", check.info.UpdatedAt.Local().Format("2006-01-02"))
			return " " + tag, " " + subtitleStyle.Render(tag)
		}
	default:
		return "", ""
	}
}

func formatDeploymentSummary(rec *config.DeploymentRecord, isRepo bool) string {
	if rec == nil || rec.DeployedAt.IsZero() {
		return "never"
	}
	base := formatDateTime(rec.DeployedAt)
	var meta []string
	if isRepo && rec.Branch != "" {
		meta = append(meta, rec.Branch)
	}
	if rec.FilesDeployed > 0 {
		if rec.FilesDeployed == 1 {
			meta = append(meta, "1 file")
		} else {
			meta = append(meta, fmt.Sprintf("%d files", rec.FilesDeployed))
		}
	}
	if len(meta) > 0 {
		return fmt.Sprintf("%s (%s)", base, strings.Join(meta, " · "))
	}
	return base
}

func formatRemoteUpdateValue(info *downloader.UpdateInfo, lastDeploy *config.DeploymentRecord, configuredBranch string) string {
	if info == nil || info.UpdatedAt.IsZero() {
		return subtitleStyle.Render("unknown")
	}
	text := formatDateTime(info.UpdatedAt)
	var meta []string
	if info.Branch != "" && info.Branch != configuredBranch {
		meta = append(meta, info.Branch)
	}
	if info.CommitSHA != "" {
		sha := info.CommitSHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		meta = append(meta, sha)
	}
	if len(meta) > 0 {
		text = fmt.Sprintf("%s (%s)", text, strings.Join(meta, " · "))
	}

	rendered := valueStyle.Render(text)
	switch compareUpdateStatus(info, lastDeploy) {
	case upgradeAvailable:
		return rendered + " · " + warnStyle.Render("Upgradable")
	case upgradeUpToDate:
		return rendered + " · " + okStyle.Render("Up to date")
	default:
		return rendered
	}
}

func formatDateTime(t time.Time) string {
	return t.Local().Format("2006-01-02 15:04")
}

func (m Model) viewAddRepo() string {
	var b strings.Builder

	b.WriteString(m.renderLine(labelStyle, "Add Custom RIME Scheme Repository"))
	b.WriteString("\n\n")

	labels := [3]string{"Name:  ", "URL:   ", "Branch:"}
	for i := range m.addInputs {
		prefix := "  "
		if i == m.addFocus {
			prefix = "> "
		}
		b.WriteString(fmt.Sprintf("%s%s %s\n", prefix, labelStyle.Render(labels[i]), m.addInputs[i].View()))
	}

	if m.errMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.renderLine(errStyle, "Error: "+m.errMsg))
		b.WriteString("\n")
	}

	b.WriteString(m.renderHelp(
		helpBinding{"tab/↑/↓", "switch field"},
		helpBinding{"enter", "next/save"},
		helpBinding{"ctrl+s", "save"},
		helpBinding{"esc", "cancel"},
	))
	b.WriteString("\n")
	return b.String()
}

func (m Model) viewAddModel() string {
	var b strings.Builder

	b.WriteString(m.renderLine(labelStyle, "Add Custom RIME Language Model"))
	b.WriteString("\n\n")

	labels := [3]string{"Name:  ", "URL:   ", "File:  "}
	for i := range m.addModelInputs {
		prefix := "  "
		if i == m.addModelFocus {
			prefix = "> "
		}
		b.WriteString(fmt.Sprintf("%s%s %s\n", prefix, labelStyle.Render(labels[i]), m.addModelInputs[i].View()))
	}

	if m.errMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.renderLine(errStyle, "Error: "+m.errMsg))
		b.WriteString("\n")
	}

	b.WriteString(m.renderHelp(
		helpBinding{"tab/↑/↓", "switch field"},
		helpBinding{"enter", "next/save"},
		helpBinding{"ctrl+s", "save"},
		helpBinding{"esc", "cancel"},
	))
	b.WriteString("\n")
	return b.String()
}

func (m Model) viewEditTarget() string {
	var b strings.Builder

	b.WriteString(m.renderLine(labelStyle, "Configure RIME Data Folder"))
	b.WriteString("\n\n")
	b.WriteString(m.targetInput.View())
	b.WriteString("\n")

	if m.errMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.renderLine(errStyle, "Error: "+m.errMsg))
		b.WriteString("\n")
	}

	b.WriteString(m.renderHelp(
		helpBinding{"enter", "save"},
		helpBinding{"esc", "cancel"},
	))
	b.WriteString("\n")
	return b.String()
}

func (m Model) viewConfirm() string {
	var b strings.Builder

	backupText := subtitleStyle.Render("OFF (default)")
	if m.backup {
		backupText = okStyle.Render("ON (will create timestamped backup)")
	}

	if m.activeKind == deployKindModel {
		filename := m.activeModel.TargetFilename()
		var lines []string
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Model:        "), valueStyle.Render(m.activeModel.Name)))
		if m.activeModel.SourceURL != "" {
			lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Source:       "), urlStyle.Render(m.activeModel.SourceURL)))
		}
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Download URL: "), urlStyle.Render(m.activeModel.DownloadURL)))
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Target File:  "), valueStyle.Render(filepath.Join(m.targetDir, filename))))
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Backup:       "), backupText))
		if lastDeploy := config.LastModelDeployment(m.cfg, m.activeModel, m.targetDir); lastDeploy != nil {
			lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Last Deployed:"), valueStyle.Render(formatDeploymentSummary(lastDeploy, false))))
			if check := m.updateChecks[modelCheckKey(m.activeModel)]; check.info != nil {
				lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Remote Update:"), formatRemoteUpdateValue(check.info, lastDeploy, "")))
			}
		} else if check := m.updateChecks[modelCheckKey(m.activeModel)]; check.info != nil {
			lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Remote Update:"), formatRemoteUpdateValue(check.info, nil, "")))
		}

		b.WriteString(m.renderBox(strings.Join(lines, "\n")))
		b.WriteString("\n")
		b.WriteString(m.renderLine(subtitleStyle, "Existing file with the same name will be replaced. Protected user RIME files will NOT be modified."))
		b.WriteString("\n")
		b.WriteString(m.renderHelp(
			helpBinding{"enter/y", "confirm & deploy"},
			helpBinding{"b", "toggle backup"},
			helpBinding{"esc/n", "back"},
		))
		b.WriteString("\n")
		return b.String()
	}

	branch := m.activeRepo.Branch
	if branch == "" {
		branch = "auto (main / master)"
	}

	lines := []string{
		fmt.Sprintf("%s %s", labelStyle.Render("Repository:   "), valueStyle.Render(m.activeRepo.Name)),
		fmt.Sprintf("%s %s", labelStyle.Render("URL:          "), urlStyle.Render(m.activeRepo.URL)),
		fmt.Sprintf("%s %s", labelStyle.Render("Branch:       "), valueStyle.Render(branch)),
		fmt.Sprintf("%s %s", labelStyle.Render("Target Dir:   "), valueStyle.Render(m.targetDir)),
		fmt.Sprintf("%s %s", labelStyle.Render("Backup:       "), backupText),
	}
	lastDeploy := config.LastRepoDeployment(m.cfg, m.activeRepo, m.targetDir)
	if lastDeploy != nil {
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Last Deployed:"), valueStyle.Render(formatDeploymentSummary(lastDeploy, true))))
	}
	if check := m.updateChecks[repoCheckKey(m.activeRepo)]; check.info != nil {
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Remote Update:"), formatRemoteUpdateValue(check.info, lastDeploy, strings.TrimSpace(m.activeRepo.Branch))))
	}
	b.WriteString(m.renderBox(strings.Join(lines, "\n")))
	b.WriteString("\n")
	b.WriteString(m.renderLine(subtitleStyle, "Protected user files (*.custom.yaml, user.yaml, installation.yaml, *.userdb, sync/, build/) will NOT be replaced."))
	b.WriteString("\n")
	b.WriteString(m.renderHelp(
		helpBinding{"enter/y", "confirm & deploy"},
		helpBinding{"b", "toggle backup"},
		helpBinding{"esc/n", "back"},
	))
	b.WriteString("\n")
	return b.String()
}

func (m Model) viewDeploying() string {
	var b strings.Builder

	b.WriteString(m.renderLine(lipgloss.NewStyle(), fmt.Sprintf("%s %s", m.spin.View(), labelStyle.Render(m.deployStage))))
	b.WriteString("\n")

	barWidth := m.progressBarWidth()

	switch m.phase {
	case phaseDownloading:
		speed := formatSpeed(m.dlBytes, m.dlStart)
		switch {
		case m.dlTotal > 0:
			pct := clampRatio(float64(m.dlBytes) / float64(m.dlTotal))
			b.WriteString(m.renderLine(lipgloss.NewStyle(), renderProgressBar(pct, barWidth)))
			b.WriteString("\n")
			info := fmt.Sprintf("%.0f%% · %s / %s", pct*100, formatBytes(m.dlBytes), formatBytes(m.dlTotal))
			if speed != "" {
				info += " · " + speed
			}
			b.WriteString(m.renderLine(subtitleStyle, info))
		case m.dlBytes > 0:
			info := fmt.Sprintf("Downloaded %s", formatBytes(m.dlBytes))
			if speed != "" {
				info += " · " + speed
			}
			b.WriteString(m.renderLine(subtitleStyle, info))
		default:
			b.WriteString(m.renderLine(subtitleStyle, "Connecting..."))
		}
		b.WriteString("\n")

	case phaseExtracting:
		if m.dlBytes > 0 {
			b.WriteString(m.renderLine(subtitleStyle, fmt.Sprintf("Archive size: %s", formatBytes(m.dlBytes))))
			b.WriteString("\n")
		}

	case phaseDeploying:
		if m.filesTotal > 0 {
			pct := clampRatio(float64(m.filesDone) / float64(m.filesTotal))
			b.WriteString(m.renderLine(lipgloss.NewStyle(), renderProgressBar(pct, barWidth)))
			b.WriteString("\n")
			b.WriteString(m.renderLine(subtitleStyle, fmt.Sprintf("%.0f%% (%d / %d files)", pct*100, m.filesDone, m.filesTotal)))
			b.WriteString("\n")
		}
		if m.currentFile != "" {
			prefix := "Replacing: "
			maxPathWidth := m.effectiveWidth() - lipgloss.Width(prefix)
			displayPath := truncateMiddle(m.currentFile, maxPathWidth)
			b.WriteString(m.renderLine(subtitleStyle, prefix+displayPath))
			b.WriteString("\n")
		}
	}

	b.WriteString(m.renderHelp(
		helpBinding{"esc", "cancel"},
	))
	b.WriteString("\n")
	return b.String()
}

func (m Model) effectiveWidth() int {
	if m.width > 0 {
		return m.width
	}
	return 80
}

func (m Model) progressBarWidth() int {
	return min(max(m.effectiveWidth()-4, 12), 40)
}

func renderProgressBar(ratio float64, width int) string {
	ratio = clampRatio(ratio)
	if width < 1 {
		width = 1
	}
	filled := int(ratio*float64(width) + 0.5)
	if filled > width {
		filled = width
	}
	return "[" +
		progressFillStyle.Render(strings.Repeat("█", filled)) +
		progressTrackStyle.Render(strings.Repeat("░", width-filled)) +
		"]"
}

func clampRatio(r float64) float64 {
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

// truncateMiddle shortens a path by omitting the middle segment with "..."
// while preserving the start and filename tail within maxWidth display columns.
func truncateMiddle(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth <= 3 {
		return strings.Repeat(".", maxWidth)
	}

	runes := []rune(s)
	avail := maxWidth - 3
	rightBudget := (avail * 3) / 5
	leftBudget := avail - rightBudget

	var left []rune
	leftW := 0
	for _, r := range runes {
		w := lipgloss.Width(string(r))
		if leftW+w > leftBudget {
			break
		}
		left = append(left, r)
		leftW += w
	}

	// Give any unused left budget back to the right side so filenames stay intact.
	rightBudget += leftBudget - leftW

	var rightRev []rune
	rightW := 0
	for i := len(runes) - 1; i >= len(left); i-- {
		r := runes[i]
		w := lipgloss.Width(string(r))
		if rightW+w > rightBudget {
			break
		}
		rightRev = append(rightRev, r)
		rightW += w
	}

	for i, j := 0, len(rightRev)-1; i < j; i, j = i+1, j-1 {
		rightRev[i], rightRev[j] = rightRev[j], rightRev[i]
	}

	return string(left) + "..." + string(rightRev)
}

func formatSpeed(downloaded int64, started time.Time) string {
	if downloaded <= 0 || started.IsZero() {
		return ""
	}
	elapsed := time.Since(started).Seconds()
	if elapsed < 0.2 {
		return ""
	}
	return formatBytes(int64(float64(downloaded)/elapsed)) + "/s"
}

func (m Model) viewResult() string {
	var b strings.Builder

	if m.lastErr != nil {
		b.WriteString(m.renderLine(errStyle, "Deploy Failed"))
		b.WriteString("\n\n")
		b.WriteString(m.renderBox(m.lastErr.Error()))
		b.WriteString("\n")
		if m.cachedDownload != nil {
			b.WriteString(m.renderLine(subtitleStyle, "Downloaded artifacts are cached locally — press 'r' to retry deploy without redownloading."))
			b.WriteString("\n")
			b.WriteString(m.renderHelp(
				helpBinding{"r", "retry deploy"},
				helpBinding{"enter/esc", "back"},
				helpBinding{"q", "quit"},
			))
		} else {
			b.WriteString(m.renderHelp(
				helpBinding{"r", "retry"},
				helpBinding{"enter/esc", "back"},
				helpBinding{"q", "quit"},
			))
		}
		b.WriteString("\n")
		return b.String()
	}

	b.WriteString(m.renderLine(okStyle, "Deploy Complete"))
	b.WriteString("\n\n")

	var lines []string
	if m.activeKind == deployKindModel {
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Language Model:  "), valueStyle.Render(m.activeModel.Name)))
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Target Dir:      "), valueStyle.Render(m.targetDir)))
		if fn := m.activeModel.TargetFilename(); fn != "" && !strings.HasSuffix(strings.ToLower(fn), ".zip") {
			lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Model File:      "), valueStyle.Render(fn)))
		}
		if m.lastResult != nil {
			lines = append(lines, fmt.Sprintf("%s %d", labelStyle.Render("Files Deployed:  "), m.lastResult.DeployedFiles))
			if m.lastResult.BackupDir != "" {
				lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Backup Created:  "), okStyle.Render(m.lastResult.BackupDir)))
			} else {
				lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Backup Created:  "), subtitleStyle.Render("none")))
			}
		}
		if !m.lastDeployedAt.IsZero() {
			lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Deployed At:     "), valueStyle.Render(formatDateTime(m.lastDeployedAt))))
		}
	} else {
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Repository:      "), valueStyle.Render(m.activeRepo.Name)))
		lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Target Dir:      "), valueStyle.Render(m.targetDir)))
		if m.lastResult != nil {
			lines = append(lines, fmt.Sprintf("%s %d", labelStyle.Render("Files Deployed:  "), m.lastResult.DeployedFiles))
			lines = append(lines, fmt.Sprintf("%s %d", labelStyle.Render("Custom Preserved:"), len(m.lastResult.SkippedProtected)))
			lines = append(lines, fmt.Sprintf("%s %d", labelStyle.Render("Metadata Skipped:"), m.lastResult.SkippedMetadata))
			if m.lastResult.BackupDir != "" {
				lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Backup Created:  "), okStyle.Render(m.lastResult.BackupDir)))
			} else {
				lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Backup Created:  "), subtitleStyle.Render("none")))
			}
		}
		if !m.lastDeployedAt.IsZero() {
			lines = append(lines, fmt.Sprintf("%s %s", labelStyle.Render("Deployed At:     "), valueStyle.Render(formatDateTime(m.lastDeployedAt))))
		}
	}
	b.WriteString(m.renderBox(strings.Join(lines, "\n")))
	b.WriteString("\n")

	if m.saveRecordWarn != "" {
		b.WriteString(m.renderLine(warnStyle, "Warning: "+m.saveRecordWarn))
		b.WriteString("\n")
	}

	if m.lastResult != nil && len(m.lastResult.SkippedProtected) > 0 {
		skipped := m.lastResult.SkippedProtected
		summary := strings.Join(skipped, ", ")
		if len(skipped) > 5 {
			summary = fmt.Sprintf("%s (+%d more)", strings.Join(skipped[:5], ", "), len(skipped)-5)
		}
		b.WriteString(m.renderLine(subtitleStyle, "Skipped user-protected files: "+summary))
		b.WriteString("\n")
	}

	nextStep := "Next step: trigger Re-deploy in your RIME input method to apply the updated scheme."
	if m.activeKind == deployKindModel {
		fn := m.activeModel.TargetFilename()
		if strings.HasSuffix(strings.ToLower(fn), ".gram") {
			modelID := strings.TrimSuffix(fn, filepath.Ext(fn))
			nextStep = fmt.Sprintf("Next step: ensure grammar/language is set to %s in your RIME schema and trigger Re-deploy.", modelID)
		} else {
			nextStep = "Next step: trigger Re-deploy in your RIME input method to apply the language model."
		}
	}
	b.WriteString(m.renderLine(warnStyle, nextStep))
	b.WriteString("\n")
	b.WriteString(m.renderHelp(
		helpBinding{"enter/esc", "back to list"},
		helpBinding{"q", "quit"},
	))
	b.WriteString("\n")
	return b.String()
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case n >= mb:
		return fmt.Sprintf("%.2f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
