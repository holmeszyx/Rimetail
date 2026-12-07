package deployer

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rimetail/internal/rime"
)

type Progress struct {
	CurrentFile string
	Done        int
	Total       int
}

type ProgressFunc func(Progress)

type Options struct {
	SourceDir  string
	TargetDir  string
	Backup     bool
	Now        func() time.Time
	OnProgress ProgressFunc
}

type Result struct {
	DeployedFiles    int
	SkippedProtected []string
	SkippedMetadata  int
	BackupDir        string
}

func Deploy(opts Options) (*Result, error) {
	if strings.TrimSpace(opts.SourceDir) == "" {
		return nil, errors.New("source directory is required")
	}
	if strings.TrimSpace(opts.TargetDir) == "" {
		return nil, errors.New("target RIME data directory is required")
	}

	srcInfo, err := os.Stat(opts.SourceDir)
	if err != nil {
		return nil, fmt.Errorf("stat source dir: %w", err)
	}
	if !srcInfo.IsDir() {
		return nil, fmt.Errorf("source path %q is not a directory", opts.SourceDir)
	}

	res := &Result{}

	if opts.Backup {
		backupDir, err := backupExisting(opts.TargetDir, opts.Now)
		if err != nil {
			return nil, fmt.Errorf("backup RIME data dir: %w", err)
		}
		res.BackupDir = backupDir
	}

	if err := os.MkdirAll(opts.TargetDir, 0o755); err != nil {
		return nil, fmt.Errorf("create target RIME dir: %w", err)
	}

	totalFiles := 0
	if opts.OnProgress != nil {
		totalFiles, err = countDeployableFiles(opts.SourceDir)
		if err != nil {
			return nil, fmt.Errorf("scan source dir: %w", err)
		}
	}

	err = filepath.WalkDir(opts.SourceDir, func(srcPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relPath, err := filepath.Rel(opts.SourceDir, srcPath)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}

		if rime.IsRepoMetadataPath(relPath) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			res.SkippedMetadata++
			return nil
		}

		if rime.IsUserCustomPath(relPath) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			res.SkippedProtected = append(res.SkippedProtected, filepath.ToSlash(relPath))
			return nil
		}

		if d.IsDir() {
			return nil
		}

		dstPath := filepath.Join(opts.TargetDir, relPath)
		if opts.OnProgress != nil {
			opts.OnProgress(Progress{
				CurrentFile: dstPath,
				Done:        res.DeployedFiles,
				Total:       totalFiles,
			})
		}
		if err := copyFile(srcPath, dstPath); err != nil {
			return fmt.Errorf("deploy %s: %w", relPath, err)
		}
		res.DeployedFiles++
		if opts.OnProgress != nil {
			opts.OnProgress(Progress{
				CurrentFile: dstPath,
				Done:        res.DeployedFiles,
				Total:       totalFiles,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	return res, nil
}

func countDeployableFiles(sourceDir string) (int, error) {
	count := 0
	err := filepath.WalkDir(sourceDir, func(srcPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relPath, err := filepath.Rel(sourceDir, srcPath)
		if err != nil {
			return err
		}
		if relPath == "." {
			return nil
		}
		if rime.IsRepoMetadataPath(relPath) || rime.IsUserCustomPath(relPath) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.IsDir() {
			count++
		}
		return nil
	})
	return count, err
}

func backupExisting(targetDir string, nowFn func() time.Time) (string, error) {
	info, err := os.Stat(targetDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("target path %q is not a directory", targetDir)
	}

	entries, err := os.ReadDir(targetDir)
	if err != nil {
		return "", err
	}
	if len(entries) == 0 {
		return "", nil
	}

	if nowFn == nil {
		nowFn = time.Now
	}
	stamp := nowFn().Format("20060102-150405")
	backupDir, err := uniqueBackupDir(filepath.Clean(targetDir) + ".backup-" + stamp)
	if err != nil {
		return "", err
	}

	if err := copyDir(targetDir, backupDir); err != nil {
		return "", err
	}
	return backupDir, nil
}

func uniqueBackupDir(base string) (string, error) {
	candidate := base
	for i := 1; i <= 1000; i++ {
		_, err := os.Stat(candidate)
		if errors.Is(err, os.ErrNotExist) {
			return candidate, nil
		}
		if err != nil {
			return "", err
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return "", fmt.Errorf("could not allocate unique backup dir for %s", base)
}

func copyDir(srcDir, dstDir string) error {
	return filepath.WalkDir(srcDir, func(srcPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		rel, err := filepath.Rel(srcDir, srcPath)
		if err != nil {
			return err
		}
		dstPath := filepath.Join(dstDir, rel)
		if d.IsDir() {
			return os.MkdirAll(dstPath, 0o755)
		}
		return copyFile(srcPath, dstPath)
	})
}

func copyFile(srcPath, dstPath string) error {
	info, err := os.Stat(srcPath)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}

	in, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer in.Close()

	mode := info.Mode().Perm()
	if mode == 0 {
		mode = 0o644
	}

	out, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}

	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}
