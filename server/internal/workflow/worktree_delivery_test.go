package workflow

import (
	"errors"
	"testing"

	"ai-dev-platform/server/internal/model"
)

func TestJoinRemotePathCrossPlatform(t *testing.T) {
	gotWin := joinRemotePath(`E:\git\smart-cs`, ".worktrees", "req-10")
	if gotWin != `E:\git\smart-cs\.worktrees\req-10` {
		t.Fatalf("windows path mismatch: got %q", gotWin)
	}
	gotWinTrail := joinRemotePath(`E:\git\smart-cs\`, ".worktrees", "req-11")
	if gotWinTrail != `E:\git\smart-cs\.worktrees\req-11` {
		t.Fatalf("windows trailing slash mismatch: got %q", gotWinTrail)
	}
	gotPosix := joinRemotePath("/srv/projects/smart-cs/", ".worktrees", "req-12")
	if gotPosix != "/srv/projects/smart-cs/.worktrees/req-12" {
		t.Fatalf("posix path mismatch: got %q", gotPosix)
	}
}

func TestResolveReqWorktree(t *testing.T) {
	projWT := &model.Project{
		LocalWorkdir:    `E:\git\smart-cs`,
		ConcurrencyMode: "worktree",
	}
	wtDir, br := resolveReqWorktree(projWT, 11)
	if wtDir != `E:\git\smart-cs\.worktrees\req-11` || br != "feat/req-11" {
		t.Fatalf("worktree mode mismatch: wtDir=%q br=%q", wtDir, br)
	}

	projBranch := &model.Project{
		LocalWorkdir:     `E:\git\smart-cs`,
		ConcurrencyMode:  "serial",
		GitBranchIsolate: true,
	}
	wtDir2, br2 := resolveReqWorktree(projBranch, 12)
	if wtDir2 != "" || br2 != "feat/req-12" {
		t.Fatalf("branch isolate mode mismatch: wtDir=%q br=%q", wtDir2, br2)
	}

	projSerial := &model.Project{
		LocalWorkdir:    `E:\git\smart-cs`,
		ConcurrencyMode: "serial",
	}
	wtDir3, br3 := resolveReqWorktree(projSerial, 13)
	if wtDir3 != "" || br3 != "" {
		t.Fatalf("serial non-isolated mode mismatch: wtDir=%q br=%q", wtDir3, br3)
	}
}

func TestNotGitRepoAutoInitEligibility(t *testing.T) {
	if !isNotGitRepoErr(errors.New("git status 失败: exit status 128 (fatal: not a git repository (or any of the parent directories): .git)")) {
		t.Fatalf("expected standard git 128 error to be recognized")
	}
	if isNotGitRepoErr(errors.New("merge conflict on README.md")) {
		t.Fatalf("merge conflict must not be treated as not-a-git-repo")
	}
	// Pure local projects (both single and multi with 0 sub-repos) are eligible for auto git init
	if !canAutoInitLocalRepo(&model.Project{RepoMode: "multi", SourceMode: "local_only", LocalWorkdir: `E:\git\equipment-booking`}) {
		t.Fatalf("expected multi+local_only project to be eligible for auto git init")
	}
	if !canAutoInitLocalRepo(&model.Project{RepoMode: "single", SourceMode: "local_only", GitURL: ""}) {
		t.Fatalf("expected single+local_only project to be eligible for auto git init")
	}
	// Remote-Git project with configured git_url must NOT auto git init over an uncloned folder
	if canAutoInitLocalRepo(&model.Project{RepoMode: "single", SourceMode: "remote_git", GitURL: "https://git.example.com/a/b.git"}) {
		t.Fatalf("remote_git project with git_url should ask user to clone instead of git init")
	}
}
