package controllers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/engigu/baihu-panel/internal/constant"
	"github.com/engigu/baihu-panel/internal/models"
	"github.com/engigu/baihu-panel/internal/utils"
)

func TestDeleteRepoPhysicalFiles(t *testing.T) {
	origScriptsDir := constant.ScriptsWorkDir
	tempRoot := t.TempDir()
	constant.ScriptsWorkDir = filepath.Join(tempRoot, "scripts")
	defer func() {
		constant.ScriptsWorkDir = origScriptsDir
	}()

	tc := &TaskController{}

	makeRepoTask := func(name string, cfg models.RepoConfig) *models.Task {
		u := models.UnifiedTaskConfig{Repo: &cfg}
		b, err := json.Marshal(u)
		if err != nil {
			t.Fatalf("marshal unified config failed: %v", err)
		}
		return &models.Task{
			Name:          name,
			Type:          constant.TaskTypeRepo,
			UnifiedConfig: models.BigText(b),
		}
	}

	t.Run("子目录下自定义仓库目录只删目标仓库不删父目录", func(t *testing.T) {
		gitDir := filepath.Join(constant.ScriptsWorkDir, "git")
		targetRepoDir := filepath.Join(gitDir, "repo_a")
		siblingRepoDir := filepath.Join(gitDir, "repo_b")

		if err := os.MkdirAll(targetRepoDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(siblingRepoDir, 0755); err != nil {
			t.Fatal(err)
		}

		task := makeRepoTask("repo-a", models.RepoConfig{
			SourceURL:   "https://github.com/example/repo-a.git",
			Branch:      "main",
			TargetPath:  constant.ScriptsDirPlaceholder + "/git",
			RepoDirName: "repo_a",
		})
		tc.deleteRepoPhysicalFiles(task)

		if _, err := os.Stat(targetRepoDir); !os.IsNotExist(err) {
			t.Fatalf("expected target repo dir %s to be deleted", targetRepoDir)
		}
		if _, err := os.Stat(gitDir); err != nil {
			t.Fatalf("expected parent dir %s to remain, got err: %v", gitDir, err)
		}
		if _, err := os.Stat(siblingRepoDir); err != nil {
			t.Fatalf("expected sibling repo dir %s to remain, got err: %v", siblingRepoDir, err)
		}
	})

	t.Run("未设置RepoDirName时按仓库标识删除子目录", func(t *testing.T) {
		sourceURL := "https://github.com/example/auto-repo.git"
		branch := "main"
		repoID := utils.GetRepoIdentifier(sourceURL, branch)

		gitDir := filepath.Join(constant.ScriptsWorkDir, "git")
		targetRepoDir := filepath.Join(gitDir, repoID)
		siblingRepoDir := filepath.Join(gitDir, "keep_me")

		if err := os.MkdirAll(targetRepoDir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(siblingRepoDir, 0755); err != nil {
			t.Fatal(err)
		}

		task := makeRepoTask("auto-repo", models.RepoConfig{
			SourceURL:  sourceURL,
			Branch:     branch,
			TargetPath: "git",
		})
		tc.deleteRepoPhysicalFiles(task)

		if _, err := os.Stat(targetRepoDir); !os.IsNotExist(err) {
			t.Fatalf("expected target repo dir %s to be deleted", targetRepoDir)
		}
		if _, err := os.Stat(siblingRepoDir); err != nil {
			t.Fatalf("expected sibling dir %s to remain, got err: %v", siblingRepoDir, err)
		}
	})

	t.Run("RepoDirName为点时不删除共享父目录", func(t *testing.T) {
		gitDir := filepath.Join(constant.ScriptsWorkDir, "shared_dir")
		if err := os.MkdirAll(gitDir, 0755); err != nil {
			t.Fatal(err)
		}

		task := makeRepoTask("shared-repo", models.RepoConfig{
			SourceURL:   "https://github.com/example/shared.git",
			Branch:      "main",
			TargetPath:  constant.ScriptsDirPlaceholder + "/shared_dir",
			RepoDirName: ".",
		})
		tc.deleteRepoPhysicalFiles(task)

		if _, err := os.Stat(gitDir); err != nil {
			t.Fatalf("expected shared dir %s to remain, got err: %v", gitDir, err)
		}
	})

	t.Run("单文件模式不删除目标父目录", func(t *testing.T) {
		dir := filepath.Join(constant.ScriptsWorkDir, "single_dir")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}

		task := makeRepoTask("single-file-repo", models.RepoConfig{
			SourceURL:  "https://github.com/example/single.git",
			Branch:     "main",
			TargetPath: constant.ScriptsDirPlaceholder + "/single_dir",
			SingleFile: true,
		})
		tc.deleteRepoPhysicalFiles(task)

		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("expected dir %s to remain for single file mode, got err: %v", dir, err)
		}
	})

	t.Run("拒绝删除ScriptsWorkDir之外的路径", func(t *testing.T) {
		outsideDir := filepath.Join(tempRoot, "outside", "repo_x")
		if err := os.MkdirAll(outsideDir, 0755); err != nil {
			t.Fatal(err)
		}

		task := makeRepoTask("escape-repo", models.RepoConfig{
			SourceURL:   "https://github.com/example/escape.git",
			Branch:      "main",
			TargetPath:  outsideDir,
			RepoDirName: "sub",
		})
		tc.deleteRepoPhysicalFiles(task)

		if _, err := os.Stat(outsideDir); err != nil {
			t.Fatalf("expected outside dir %s not to be deleted, got err: %v", outsideDir, err)
		}
	})
}
