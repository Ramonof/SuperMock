package openapigit

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

var (
	ErrFile       = errors.New("expected a regular UTF-8 OpenAPI file of at most 2 MiB in the configured branch")
	ErrPush       = errors.New("push rejected; check write access and refresh the remote version")
	ErrNoDocument = errors.New("save an OpenAPI document before pushing")
)

type Conflict struct{ Token string }

func (*Conflict) Error() string {
	return "The destination has independent changes. Review both versions before replacing it."
}

// Transfer is a frozen view of a single branch head. No working tree is
// checked out, so repository filters, symlinks and hooks are never executed.
type Transfer struct {
	repo     *repository
	Document string
	Digest   string
	push     bool
	mode     string
}

func (t *Transfer) Close() { t.repo.close() }

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func Prepare(ctx context.Context, project int, s Settings, local string, push bool, confirmation string) (*Transfer, error) {
	if push && local == "" {
		return nil, ErrNoDocument
	}
	r, err := openRepository(ctx, project, s)
	if err != nil {
		return nil, err
	}
	transfer, err := r.prepare(ctx, local, push, confirmation)
	if err != nil {
		r.close()
		return nil, err
	}
	return transfer, nil
}

func (r *repository) prepare(ctx context.Context, local string, push bool, confirmation string) (*Transfer, error) {
	s := r.settings
	if _, err := r.git(ctx, nil, "fetch", "--no-tags", "--no-recurse-submodules", "--depth=1", "--", s.Repository, "refs/heads/"+s.Branch); err != nil {
		return nil, err
	}
	line, err := r.git(ctx, nil, "ls-tree", "-z", "FETCH_HEAD", "--", s.File)
	if err != nil {
		return nil, err
	}
	mode := "100644"
	var remote, remoteDigest string
	if len(line) > 0 {
		fields := strings.Fields(string(line))
		if len(fields) != 4 || fields[1] != "blob" || fields[0] != "100644" && fields[0] != "100755" {
			return nil, ErrFile
		}
		mode = fields[0]
		size, err := r.git(ctx, nil, "cat-file", "-s", fields[2])
		if err != nil {
			return nil, err
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(size)))
		if err != nil || n > 2<<20 || n < 0 {
			return nil, ErrFile
		}
		content, err := r.git(ctx, nil, "cat-file", "blob", fields[2])
		if err != nil || !utf8.Valid(content) {
			return nil, ErrFile
		}
		remote = string(content)
		remoteDigest = digest(remote)
	} else if !push {
		return nil, ErrFile
	}
	localDigest := ""
	if local != "" {
		localDigest = digest(local)
	}
	source, target := remoteDigest, localDigest
	doc := remote
	if push {
		source, target = localDigest, remoteDigest
		doc = local
	}
	if source != target && target != s.SyncedDigest {
		token := digest(strings.Join([]string{s.Revision, source, target, strconv.FormatBool(push)}, "\n"))
		if confirmation != token {
			return nil, &Conflict{Token: token}
		}
	}
	return &Transfer{repo: r, Document: doc, Digest: source, push: push && source != target, mode: mode}, nil
}

// Push preserves unrelated files and appends a normal commit. A concurrent
// remote update after Prepare is protected by Git's fast-forward check.
func (t *Transfer) Push(ctx context.Context) error {
	if !t.push {
		return nil
	}
	r := t.repo
	if _, err := r.git(ctx, nil, "read-tree", "FETCH_HEAD"); err != nil {
		return err
	}
	blob, err := r.git(ctx, []byte(t.Document), "hash-object", "-w", "--stdin")
	if err != nil {
		return err
	}
	if _, err = r.git(ctx, nil, "update-index", "--add", "--cacheinfo", t.mode, strings.TrimSpace(string(blob)), r.settings.File); err != nil {
		return ErrFile
	}
	tree, err := r.git(ctx, nil, "write-tree")
	if err != nil {
		return err
	}
	commit, err := r.git(ctx, nil, "commit-tree", strings.TrimSpace(string(tree)), "-p", "FETCH_HEAD", "-m", "Update OpenAPI specification from SuperMock")
	if err != nil {
		return err
	}
	_, err = r.git(ctx, nil, "push", "--porcelain", "--", r.settings.Repository, strings.TrimSpace(string(commit))+":refs/heads/"+r.settings.Branch)
	if err != nil {
		return ErrPush
	}
	return nil
}
