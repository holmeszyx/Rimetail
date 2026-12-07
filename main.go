package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"rimetail/internal/config"
	"rimetail/internal/rime"
	"rimetail/internal/tui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "rimetail: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	store, err := config.DefaultStore()
	if err != nil {
		return err
	}

	cfg, err := store.Load()
	if err != nil {
		return err
	}

	targetDir := cfg.RimeDataDir
	if targetDir == "" {
		detected, err := rime.DetectDataDir()
		if err == nil {
			targetDir = detected
		}
	}

	model := tui.NewModel(store, cfg, targetDir, tui.NewDefaultRunner())
	program := tea.NewProgram(model, tea.WithAltScreen())
	_, err = program.Run()
	return err
}
