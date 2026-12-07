package deployer

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeployPreservesUserCustomFilesAndSkipsBackupByDefault(t *testing.T) {
	srcDir := t.TempDir()
	dstDir := t.TempDir()

	// Pre-populate target RIME directory with user custom files and an old scheme file.
	writeTestFile(t, filepath.Join(dstDir, "default.custom.yaml"), "patch:\n  menu/page_size: 9\n")
	writeTestFile(t, filepath.Join(dstDir, "weasel.custom.yaml"), "patch:\n  style/color_scheme: dark\n")
	writeTestFile(t, filepath.Join(dstDir, "my_own.schema.yaml"), "schema:\n  schema_id: my_own\n")
	writeTestFile(t, filepath.Join(dstDir, "installation.yaml"), "installation_id: local-machine\n")
	writeTestFile(t, filepath.Join(dstDir, "default.yaml"), "old default")

	// Populate downloaded scheme repo (including a custom file & repo metadata that must be skipped).
	writeTestFile(t, filepath.Join(srcDir, "default.yaml"), "new default")
	writeTestFile(t, filepath.Join(srcDir, "rime_mint.schema.yaml"), "schema:\n  schema_id: rime_mint\n")
	writeTestFile(t, filepath.Join(srcDir, "dicts", "rime_mint.dict.yaml"), "name: rime_mint\n")
	writeTestFile(t, filepath.Join(srcDir, "default.custom.yaml"), "repo should not replace user custom")
	writeTestFile(t, filepath.Join(srcDir, "installation.yaml"), "repo should not replace installation")
	writeTestFile(t, filepath.Join(srcDir, "README.md"), "# oh-my-rime")
	writeTestFile(t, filepath.Join(srcDir, ".github", "workflows", "ci.yml"), "name: ci")

	var events []Progress
	res, err := Deploy(Options{
		SourceDir: srcDir,
		TargetDir: dstDir,
		Backup:    false,
		OnProgress: func(p Progress) {
			events = append(events, p)
		},
	})
	if err != nil {
		t.Fatalf("Deploy failed: %v", err)
	}
	if len(events) == 0 {
		t.Fatal("expected OnProgress events during deploy")
	}
	last := events[len(events)-1]
	if last.Total != 3 || last.Done != 3 {
		t.Fatalf("last progress = %+v, want Done=3 Total=3", last)
	}
	if last.CurrentFile == "" {
		t.Fatal("expected CurrentFile to be populated in progress events")
	}

	if res.BackupDir != "" {
		t.Fatalf("expected no backup when Backup=false, got %q", res.BackupDir)
	}
	if res.DeployedFiles != 3 {
		t.Fatalf("DeployedFiles = %d, want 3", res.DeployedFiles)
	}
	if len(res.SkippedProtected) != 2 {
		t.Fatalf("SkippedProtected = %v, want 2 entries", res.SkippedProtected)
	}
	if res.SkippedMetadata != 1 {
		t.Fatalf("SkippedMetadata = %d, want 1 (README.md)", res.SkippedMetadata)
	}

	assertFileContent(t, filepath.Join(dstDir, "default.yaml"), "new default")
	assertFileContent(t, filepath.Join(dstDir, "rime_mint.schema.yaml"), "schema:\n  schema_id: rime_mint\n")
	assertFileContent(t, filepath.Join(dstDir, "dicts", "rime_mint.dict.yaml"), "name: rime_mint\n")
	assertFileContent(t, filepath.Join(dstDir, "default.custom.yaml"), "patch:\n  menu/page_size: 9\n")
	assertFileContent(t, filepath.Join(dstDir, "weasel.custom.yaml"), "patch:\n  style/color_scheme: dark\n")
	assertFileContent(t, filepath.Join(dstDir, "my_own.schema.yaml"), "schema:\n  schema_id: my_own\n")
	assertFileContent(t, filepath.Join(dstDir, "installation.yaml"), "installation_id: local-machine\n")

	if _, err := os.Stat(filepath.Join(dstDir, "README.md")); !os.IsNotExist(err) {
		t.Fatal("README.md should not be copied to RIME dir")
	}
	if _, err := os.Stat(filepath.Join(dstDir, ".github")); !os.IsNotExist(err) {
		t.Fatal(".github should not be copied to RIME dir")
	}
}

func TestDeployWithBackupEnabled(t *testing.T) {
	root := t.TempDir()
	srcDir := filepath.Join(root, "src")
	dstDir := filepath.Join(root, "Rime")

	writeTestFile(t, filepath.Join(dstDir, "default.yaml"), "before")
	writeTestFile(t, filepath.Join(dstDir, "default.custom.yaml"), "user custom")
	writeTestFile(t, filepath.Join(srcDir, "default.yaml"), "after")

	fixedTime := time.Date(2026, 12, 7, 14, 30, 0, 0, time.UTC)
	res, err := Deploy(Options{
		SourceDir: srcDir,
		TargetDir: dstDir,
		Backup:    true,
		Now:       func() time.Time { return fixedTime },
	})
	if err != nil {
		t.Fatalf("Deploy with backup failed: %v", err)
	}

	wantBackup := dstDir + ".backup-20261207-143000"
	if res.BackupDir != wantBackup {
		t.Fatalf("BackupDir = %q, want %q", res.BackupDir, wantBackup)
	}
	assertFileContent(t, filepath.Join(wantBackup, "default.yaml"), "before")
	assertFileContent(t, filepath.Join(wantBackup, "default.custom.yaml"), "user custom")
	assertFileContent(t, filepath.Join(dstDir, "default.yaml"), "after")

	// Second backup at the same timestamp must allocate a unique directory.
	res2, err := Deploy(Options{
		SourceDir: srcDir,
		TargetDir: dstDir,
		Backup:    true,
		Now:       func() time.Time { return fixedTime },
	})
	if err != nil {
		t.Fatalf("second Deploy with backup failed: %v", err)
	}
	if res2.BackupDir != wantBackup+"-1" {
		t.Fatalf("second BackupDir = %q, want %q", res2.BackupDir, wantBackup+"-1")
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func assertFileContent(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(got) != want {
		t.Fatalf("file %s = %q, want %q", path, string(got), want)
	}
}
