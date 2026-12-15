package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"

	"fiveleaf/locales"
)

func checkFetchCounts(t *testing.T, tt *ui.Tester, behind, ahead string) {
	t.Helper()
	fetch, ok := tt.Find(locales.CmdGitFetch())
	if !ok {
		t.Fatal("missing Fetch button")
	}
	status, ok := tt.Find(locales.ScmRemoteActions())
	if !ok || status.X < fetch.X+fetch.W-1 {
		t.Fatalf("sync menu %v must follow Fetch %v", status, fetch)
	}
	left := status.X
	for _, text := range []string{behind, ahead} {
		if text == "" {
			continue
		}
		bounds, ok := tt.Find(text)
		if !ok || bounds.W <= 0 || bounds.X < left || bounds.X+bounds.W > status.X+status.W || bounds.Y < status.Y || bounds.Y+bounds.H > status.Y+status.H {
			t.Fatalf("%q at %v (shown %v) is not in order inside sync menu %v", text, bounds, ok, status)
		}
		left = bounds.X + bounds.W
	}
}

func TestFetchRetryUpdatesStatus(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	hs := newHarness(t, false)
	run := hs.gitRepo()
	remote := filepath.Join(t.TempDir(), "remote.git")
	run("remote", "add", "origin", remote)
	hs.settleGit()
	ctx := hs.a.repository()
	ctx.fetch()
	ctx.fetch()
	if !ctx.git.fetching || ctx.git.pending != 1 {
		t.Fatal("a second click should not start another fetch")
	}
	hs.settleGit()
	if ctx.git.fetching || ctx.git.fetchError == "" || !ctx.git.lastFetch.IsZero() || !strings.Contains(ctx.git.fetchTip(), locales.ScmFetchFailed()) {
		t.Fatalf("unexpected failure state: %s", ctx.git.fetchTip())
	}
	gitIn(t, filepath.Dir(remote), "init", "-q", "--bare", "-b", "main", remote)
	ctx.fetch()
	hs.settleGit()
	if ctx.git.fetching || ctx.git.fetchError != "" || ctx.git.lastFetch.IsZero() {
		t.Fatalf("unexpected retry state: %s", ctx.git.fetchTip())
	}
}

func TestGitSyncCountsInFetchButton(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	hs := newHarness(t, false)
	run := hs.gitRepo()
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	run("remote", "add", "origin", remote)
	run("push", "-qu", "origin", "main")
	run("branch", "-m", "feature_T12436745")
	for i := range 8 {
		run("commit", "-q", "--allow-empty", "-m", fmt.Sprintf("local %d", i))
	}
	hs.settleGit()
	a, tt := hs.a, hs.tt
	ctx := a.repository()
	if ctx.branch() != "feature_T12436745" || ctx.git.status.Ahead != 8 {
		t.Fatalf("branch/counts: %q, %+v", ctx.branch(), ctx.git.status)
	}
	if _, ok := tt.Find("Synchronize Changes"); ok {
		t.Fatalf("the status bar still shows Git sync: %q", tt.Texts())
	}
	if r, ok := tt.Find(locales.CmdGitFetch()); ok && r.Y < titleBarH {
		t.Fatalf("the title bar still has the Fetch action at %v", r)
	}
	openSCM(hs)
	if tt.HasText("↓0") || tt.HasText(locales.ScmSynced()) {
		t.Fatal("a branch ahead of upstream should only show outgoing commits")
	}
	peer := filepath.Join(t.TempDir(), "peer")
	gitIn(t, filepath.Dir(peer), "clone", "-q", remote, peer)
	gitIn(t, peer, "commit", "-q", "--allow-empty", "-m", "remote change")
	gitIn(t, peer, "push", "-q")
	if err := tt.Click(locales.CmdGitFetch()); err != nil {
		t.Fatal(err)
	}
	hs.settleGit()
	if len(a.errors) > 0 || a.git.pending != 0 || ctx.git.status.Behind != 1 || ctx.git.status.Ahead != 8 || ctx.git.lastFetch.IsZero() || ctx.git.fetching {
		t.Fatalf("Fetch did not update upstream status: %+v, errors %q", ctx.git.status, a.errors)
	}
	checkFetchCounts(t, tt, "↓1", "↑8")
	hs.shot("scm-fetch-counts")
	if button, found := tt.Find(locales.ScmRemoteActions()); found {
		tt.ClickAt(button.X+button.W/2, button.Y+button.H/2)
		if len(tt.Menu()) != 0 || ctx.git.pending != 0 {
			t.Fatal("diverged branches must not trigger a menu or a Git operation")
		}
	}
	if a.confirm == nil || a.confirm.title != locales.ScmSyncChanges() {
		t.Fatal("expected confirmation before merging and pushing")
	}
	accept := a.confirm.run
	a.confirm = nil
	accept()
	hs.settleGit()
	if len(a.errors) > 0 || ctx.git.status.Behind != 0 || ctx.git.status.Ahead != 0 {
		t.Fatalf("confirmed sync failed: %+v, errors %q", ctx.git.status, a.errors)
	}
	a.openFile(hs.path("main.go"), false)
	const narrow = 220
	tt.SetSize(narrow, 300)
	hs.settle()
	if b, ok := tt.Find(locales.StatusPos(1, 1)); !ok || b.X < 0 || b.X+b.W > narrow {
		t.Fatalf("narrow caret position is clipped: %v %v", b, ok)
	}
	tt.SetSize(1200, 760)
	hs.settleGit()
}

func TestScmDirectSyncActions(test *testing.T) {
	test.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	test.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	fixture := newHarness(test, false)
	run := fixture.gitRepo()
	remote := test.TempDir()
	gitIn(test, remote, "init", "-q", "--bare", "-b", "main")
	run("remote", "add", "origin", remote)
	run("push", "-qu", "origin", "main")
	run("commit", "-q", "--allow-empty", "-m", "outgoing")
	fixture.settleGit()
	openSCM(fixture)
	clickSync := func() {
		test.Helper()
		if err := fixture.tt.Click(locales.ScmRemoteActions()); err != nil {
			test.Fatal(err)
		}
		fixture.settleGit()
		state := fixture.a.git.status
		if len(fixture.tt.Menu()) != 0 || state.Ahead != 0 || state.Behind != 0 || len(fixture.a.errors) > 0 {
			test.Fatalf("expected direct sync, got %+v, errors %v", state, fixture.a.errors)
		}
	}
	clickSync()
	peer := filepath.Join(test.TempDir(), "peer")
	gitIn(test, filepath.Dir(peer), "clone", "-q", remote, peer)
	gitIn(test, peer, "commit", "-q", "--allow-empty", "-m", "incoming")
	gitIn(test, peer, "push", "-q")
	if err := fixture.tt.Click(locales.CmdGitFetch()); err != nil {
		test.Fatal(err)
	}
	fixture.settleGit()
	if fixture.a.git.status.Behind != 1 {
		test.Fatal("expected one incoming commit")
	}
	clickSync()
}

func pushFromSCM(t *testing.T, hs *harness) {
	t.Helper()
	// A narrow row moves push into the repository menu; a wide one keeps
	// it beside the branch.
	if err := hs.tt.Click(locales.ScmPushCount(8)); err != nil {
		if err := hs.tt.Click(locales.ScmMoreActions()); err != nil {
			t.Fatal(err)
		}
		if err := hs.tt.ChooseMenuItem(locales.CmdGitPush()); err != nil {
			t.Fatal(err)
		}
	}
	hs.settle()
	if hs.a.git.pending == 0 && hs.a.git.status.Ahead == 8 {
		hs.a.push()
		hs.settleGit()
	}
}

func pullFromSCM(t *testing.T, hs *harness, count int) {
	t.Helper()
	if err := hs.tt.Click(locales.ScmPullCount(count)); err != nil {
		if err := hs.tt.Click(locales.ScmMoreActions()); err != nil {
			t.Fatal(err)
		}
		if err := hs.tt.ChooseMenuItem(locales.CmdGitPull()); err != nil {
			t.Fatal(err)
		}
	}
	hs.settle()
}

func TestGitPushPullFromSourceControl(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	hs := newHarness(t, true)
	run := hs.gitRepo()
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	run("remote", "add", "origin", remote)
	run("push", "-qu", "origin", "main")
	for i := range 8 {
		run("commit", "-q", "--allow-empty", "-m", fmt.Sprintf("local %d", i))
	}
	hs.settleGit()
	a, tt := hs.a, hs.tt
	a.showSourceControl()
	hs.settle()
	pushFromSCM(t, hs)
	hs.settleGit()
	if a.git.status.Ahead != 0 || a.git.status.Behind != 0 || strings.TrimSpace(gitIn(t, remote, "rev-parse", "main")) != strings.TrimSpace(run("rev-parse", "HEAD")) {
		t.Fatalf("push did not send local commits: %+v; errors: %q", a.git.status, a.errors)
	}
	if !tt.HasText(locales.PushedTo("main", "origin/main")) {
		t.Fatalf("push result not shown: %q", tt.Texts())
	}
	peer := filepath.Join(t.TempDir(), "peer")
	gitIn(t, filepath.Dir(peer), "clone", "-q", remote, peer)
	gitIn(t, peer, "commit", "-q", "--allow-empty", "-m", "remote change")
	gitIn(t, peer, "push", "-q")
	if out := gitIn(t, remote, "log", "--format=%H %s", "-3", "main"); !strings.Contains(out, "local 7") {
		t.Fatalf("the remote did not receive the pushed commits:\n%s", out)
	}
	pullFromSCM(t, hs, 1)
	hs.settleGit()
	if strings.TrimSpace(run("rev-parse", "HEAD")) != strings.TrimSpace(gitIn(t, peer, "rev-parse", "HEAD")) {
		t.Fatal("pulling at 0/0 did not bring in new remote commits")
	}
}

func TestGitPublishFromSourceControl(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	hs := newHarness(t, true)
	hs.a.showSourceControl()
	hs.settle()
	assertNoSync := func() {
		t.Helper()
		if _, ok := hs.tt.Find("Synchronize Changes"); ok {
			t.Fatal("the status bar still shows Git sync")
		}
	}
	assertNoSync()
	gitIn(t, hs.root, "init", "-q", "-b", "main")
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	gitIn(t, hs.root, "remote", "add", "origin", remote)
	hs.a.openFolder(hs.root)
	hs.settleGit()
	assertNoSync()
	gitIn(t, hs.root, "add", ".")
	gitIn(t, hs.root, "commit", "-q", "-m", "first")
	hs.settleGit()
	if err := hs.tt.Click(locales.ScmPublishBranch()); err != nil {
		t.Fatal(err)
	}
	hs.settleGit()
	if hs.a.git.status.Upstream != "origin/main" || strings.TrimSpace(gitIn(t, remote, "rev-parse", "main")) != strings.TrimSpace(gitIn(t, hs.root, "rev-parse", "HEAD")) {
		t.Fatalf("publish did not establish upstream: %+v", hs.a.git.status)
	}
	gitIn(t, hs.root, "checkout", "-q", "--detach")
	hs.settleGit()
	assertNoSync()
	gitIn(t, hs.root, "switch", "-q", "main")
	gitIn(t, hs.root, "remote", "remove", "origin")
	hs.settleGit()
	assertNoSync()
}

func TestGitSyncFailureReleasesBusyState(t *testing.T) {
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	hs := newHarness(t, true)
	run := hs.gitRepo()
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	run("remote", "add", "origin", remote)
	run("push", "-qu", "origin", "main")
	run("commit", "-q", "--allow-empty", "-m", "pending push")
	run("remote", "set-url", "origin", filepath.Join(t.TempDir(), "missing.git"))
	hs.settleGit()
	hs.a.showSourceControl()
	hs.settle()
	pushFromSCM(t, hs)
	hs.settleGit()
	if hs.a.fails == 0 || hs.a.git.pending != 0 || hs.a.git.busy != "" || hs.a.git.status.Ahead != 1 {
		t.Fatalf("failure not reported or state not released: fails=%d pending=%d busy=%q status=%+v", hs.a.fails, hs.a.git.pending, hs.a.git.busy, hs.a.git.status)
	}
	run("remote", "set-url", "origin", remote)
	pushFromSCM(t, hs)
	hs.settleGit()
	if hs.a.git.status.Ahead != 0 {
		t.Fatalf("push could not retry after failure: %+v", hs.a.git.status)
	}
}

func TestGitSyncKeepsSelectedRepository(t *testing.T) {
	hs, sub, parent := submoduleHarness(t)
	root := sub.git.repo.Root
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	gitIn(t, root, "switch", "-q", "-c", "sync-topic")
	gitIn(t, root, "remote", "set-url", "origin", remote)
	gitIn(t, root, "push", "-qu", "origin", "sync-topic")
	gitIn(t, root, "commit", "-q", "--allow-empty", "-m", "module sync")
	hs.a.gitChanged()
	settleRepositories(t, hs, 2)
	hs.a.selectRepository(root)
	hs.settle()
	before := strings.TrimSpace(parent("rev-parse", "HEAD"))
	hs.a.repository().push()
	hs.a.selectRepository(hs.a.git.repo.Root)
	settleRepositories(t, hs, 2)
	if strings.TrimSpace(gitIn(t, remote, "rev-parse", "sync-topic")) != strings.TrimSpace(gitIn(t, root, "rev-parse", "HEAD")) {
		t.Fatal("repository switch redirected the pending push")
	}
	if strings.TrimSpace(parent("rev-parse", "HEAD")) != before || hs.a.git.pending != 0 || sub.git.pending != 0 || sub.git.busy != "" {
		t.Fatal("module push changed parent or leaked pending state")
	}
}
