package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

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

			if i == m.cursor {
				plain := fmt.Sprintf("> %s %s %s%s", repo.Name, badgeText, repo.URL, branch)
				b.WriteString(m.renderLine(selectedRowStyle, plain))
			} else {
				line := fmt.Sprintf("  %s %s %s%s", repo.Name, badge, urlStyle.Render(repo.URL), subtitleStyle.Render(branch))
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

			if i == m.modelCursor {
				plain := fmt.Sprintf("> %s %s %s%s", model.Name, badgeText, displayURL, fileTag)
				b.WriteString(m.renderLine(selectedRowStyle, plain))
			} else {
				line := fmt.Sprintf("  %s %s %s%s", model.Name, badge, urlStyle.Render(displayURL), subtitleStyle.Render(fileTag))
				b.WriteString(m.renderLine(normalRowStyle, line))
			}
			b.WriteString("\n")
		}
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

	b.WriteString(m.renderLine(helpStyle, "↑/↓ navigate · ←/→/tab switch · enter deploy · b backup · a add · d delete · t RIME dir · q quit"))
	b.WriteString("\n")
	return b.String()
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

	b.WriteString(m.renderLine(helpStyle, "tab/↑/↓ switch field · enter next/save · ctrl+s save · esc cancel"))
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

	b.WriteString(m.renderLine(helpStyle, "tab/↑/↓ switch field · enter next/save · ctrl+s save · esc cancel"))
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

	b.WriteString(m.renderLine(helpStyle, "enter save · esc cancel"))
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

		b.WriteString(m.renderBox(strings.Join(lines, "\n")))
		b.WriteString("\n")
		b.WriteString(m.renderLine(subtitleStyle, "Existing file with the same name will be replaced. Protected user RIME files will NOT be modified."))
		b.WriteString("\n")
		b.WriteString(m.renderLine(helpStyle, "enter/y confirm & deploy · b toggle backup · esc/n back"))
		b.WriteString("\n")
		return b.String()
	}

	branch := m.activeRepo.Branch
	if branch == "" {
		branch = "auto (main / master)"
	}

	summary := fmt.Sprintf(
		"%s %s\n%s %s\n%s %s\n%s %s\n%s %s",
		labelStyle.Render("Repository:   "), valueStyle.Render(m.activeRepo.Name),
		labelStyle.Render("URL:          "), urlStyle.Render(m.activeRepo.URL),
		labelStyle.Render("Branch:       "), valueStyle.Render(branch),
		labelStyle.Render("Target Dir:   "), valueStyle.Render(m.targetDir),
		labelStyle.Render("Backup:       "), backupText,
	)
	b.WriteString(m.renderBox(summary))
	b.WriteString("\n")
	b.WriteString(m.renderLine(subtitleStyle, "Protected user files (*.custom.yaml, user.yaml, installation.yaml, *.userdb, sync/, build/) will NOT be replaced."))
	b.WriteString("\n")
	b.WriteString(m.renderLine(helpStyle, "enter/y confirm & deploy · b toggle backup · esc/n back"))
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

	b.WriteString(m.renderLine(helpStyle, "esc cancel"))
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
			b.WriteString(m.renderLine(helpStyle, "r retry deploy · enter/esc back · q quit"))
		} else {
			b.WriteString(m.renderLine(helpStyle, "r retry · enter/esc back · q quit"))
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
	}
	b.WriteString(m.renderBox(strings.Join(lines, "\n")))
	b.WriteString("\n")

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
	b.WriteString(m.renderLine(helpStyle, "enter/esc back to list · q quit"))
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
