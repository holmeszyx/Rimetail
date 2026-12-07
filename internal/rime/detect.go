package rime

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

func DetectDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home dir: %w", err)
	}
	return detectDataDir(runtime.GOOS, os.Getenv, home, dirExists)
}

func defaultCandidates(goos string, getenv func(string) string, home string) []string {
	switch goos {
	case "windows":
		if appData := getenv("APPDATA"); appData != "" {
			return []string{filepath.Join(appData, "Rime")}
		}
		return []string{filepath.Join(home, "AppData", "Roaming", "Rime")}
	case "darwin":
		return []string{filepath.Join(home, "Library", "Rime")}
	case "linux":
		return []string{
			filepath.Join(home, ".local", "share", "fcitx5", "rime"),
			filepath.Join(home, ".config", "ibus", "rime"),
			filepath.Join(home, ".config", "fcitx", "rime"),
			filepath.Join(home, ".var", "app", "org.fcitx.Fcitx5", "data", "fcitx5", "rime"),
		}
	default:
		return nil
	}
}

func detectDataDir(goos string, getenv func(string) string, home string, exists func(string) bool) (string, error) {
	candidates := defaultCandidates(goos, getenv, home)
	if len(candidates) == 0 {
		return "", fmt.Errorf("unsupported operating system %q: set RIME data folder manually", goos)
	}
	for _, c := range candidates {
		if exists(c) {
			return c, nil
		}
	}
	return candidates[0], nil
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	return info.IsDir()
}
