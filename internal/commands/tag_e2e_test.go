package commands

import (
	"ezgit/internal/gittest"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// e2eCreateSignedLikeTag makes a tag object whose raw body ends with a PGP signature block,
// without requiring gpg: for-each-ref's %(contents:signature) atom only looks for the trailing
// marker text, so a hand-built tag object exercises the same code path a real `git tag -s` would.
func e2eCreateSignedLikeTag(t *testing.T, repo *gittest.Repo, name, commit, message string) {
	t.Helper()
	body := fmt.Sprintf("object %s\ntype commit\ntag %s\ntagger Test <test@example.com> 1700000000 +0000\n\n%s\n-----BEGIN PGP SIGNATURE-----\n\nfakefakefake\n-----END PGP SIGNATURE-----\n",
		commit, name, message)
	path := filepath.Join(t.TempDir(), "tagbody.txt")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(repo.Git("hash-object", "-t", "tag", "-w", path))
	repo.Git("update-ref", "refs/tags/"+name, hash)
}

// TestE2ETagRenameSigned checks that renaming a signed tag keeps its message, including the
// signature's text, and warns that it can no longer verify under the new name.
func TestE2ETagRenameSigned(t *testing.T) {
	t.Parallel()
	repo := e2eRepo(t)
	commit := e2eGit(repo, "rev-parse", "HEAD")
	e2eCreateSignedLikeTag(t, repo, "v1", commit, "release notes")

	out, code := runEzgit(t, repo, "", "tag", "rename", "v1", "v2")
	ezgitCheck(t, out, code, 0, "Renamed 'v1' to 'v2'", "signature text in its message", "can't verify")

	newMessage := e2eGit(repo, "for-each-ref", "--format=%(contents)", "refs/tags/v2")
	if !strings.Contains(newMessage, "release notes") || !strings.Contains(newMessage, "BEGIN PGP SIGNATURE") {
		t.Errorf("new tag's message = %q, want it to keep the original message and signature text", newMessage)
	}
	if e2eGit(repo, "tag", "-l", "v1") != "" {
		t.Error("the old tag 'v1' still exists")
	}
}
