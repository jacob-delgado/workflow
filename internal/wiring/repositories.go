// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package wiring

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jacob-delgado/workflow/internal/config"
	"github.com/jacob-delgado/workflow/internal/forge"
	"github.com/jacob-delgado/workflow/internal/gitrepo"
	"github.com/jacob-delgado/workflow/internal/loop"
	"github.com/jacob-delgado/workflow/internal/sanitize"
	"github.com/jacob-delgado/workflow/internal/seams"
	"github.com/jacob-delgado/workflow/internal/workdirs"
)

// Workspace is where the interface runs: the repository's root, or the directory
// it was started in when there is no repository, origin's URL, and the base
// remote.
type Workspace struct {
	Root string
	// Remote is origin's URL, what the store keys the repository by, so a
	// fork's clone keeps what it kept under its own fork.
	Remote string
	// Base is the base remote, where the forge's pull requests, CI and issues
	// are read: upstream in a fork's clone, origin otherwise.
	Base gitrepo.Remote
	// Dir is the directory the session was started in, Root or one within it,
	// with every link resolved.
	Dir string
	// Repository reports Root a repository's root rather than a directory
	// outside one.
	Repository bool
}

// Locate reads the repository dir is in. Outside one, every git action fails on
// its own and says why, so this is not an error.
func (e Environment) Locate(ctx context.Context, dir string) Workspace {
	// git names the root with every link resolved; the directory is read the
	// same way, so the path from one to the other never climbs out.
	resolved, err := filepath.EvalSymlinks(dir)
	if err == nil {
		dir = resolved
	}

	repo, err := gitrepo.At(e.git, dir).Describe(ctx)
	if err != nil {
		return Workspace{Root: dir, Remote: "", Base: gitrepo.Remote{}, Dir: dir, Repository: false}
	}

	return Workspace{Root: repo.Root, Remote: repo.Origin, Base: repo.Base, Dir: dir, Repository: true}
}

// headOf is where branch's pull request is opened from: the branch alone when
// it is pushed to the base remote, else the branch on the fork its push remote
// names. Only the fork's path is read from that remote: the forge is the
// base's, so a host alias the remote's URL uses for SSH still finds it. A push
// remote whose URL names no repository is refused, naming the remote, and so
// is one git could not read.
func (e Environment) headOf(ctx context.Context, where Workspace, branch string) (forge.Head, error) {
	repo := gitrepo.At(e.git, where.Root)

	pushRemote, err := repo.PushRemote(ctx, branch)
	if err != nil {
		return forge.Head{}, err
	}

	if pushRemote == where.Base.Name {
		return forge.Head{Branch: branch, Fork: ""}, nil
	}

	fork, err := forge.ParseRemote(repo.RemoteURL(ctx, pushRemote))
	if err != nil {
		return forge.Head{}, fmt.Errorf("reading %s, where %s is pushed: %w", pushRemote, branch, err)
	}

	return forge.Head{Branch: branch, Fork: fork.Path}, nil
}

// Name names the repository as a person reads it: its forge path, which
// carries no credential, or else its directory's name.
func (w Workspace) Name() string {
	repo, parsed := parsedRemote(w)
	if !parsed {
		return filepath.Base(w.Root)
	}

	return repo.Path
}

// repoKey names the repository the store keys its state by: the origin remote's
// host and path where there is one, so the same repository shares it across
// clones, and the working tree's root otherwise. The remote is parsed to its
// host and path, never used raw, because an HTTPS remote can carry a credential
// in its userinfo and the store must never hold a secret.
func repoKey(where Workspace) string {
	repo, parsed := parsedRemote(where)
	if !parsed {
		return where.Root
	}

	return repo.Host + "/" + repo.Path
}

// parsedRemote is the origin remote parsed to its host and path, and whether
// there is one that parses.
func parsedRemote(where Workspace) (forge.Repo, bool) {
	if where.Remote == "" {
		return forge.Repo{}, false
	}

	repo, err := forge.ParseRemote(where.Remote)
	if err != nil {
		return forge.Repo{}, false
	}

	return repo, true
}

// repositoriesDeps is what a surface asks of the directories it can work in:
// where this session works, and any other directory read the same way, with
// the home file and the key of the section of it that would apply there,
// each read under the context it is asked under; and the desktop's folder
// dialog, where it offers one.
func (e Environment) repositoriesDeps(cfg config.Config, where Workspace) seams.Repositories {
	return seams.Repositories{
		Here: placeOf(where, cfg.Path),
		Home: e.Home,
		Look: func(ctx context.Context, dir string) (seams.Place, error) {
			err := workdirs.Check(dir)
			if err != nil {
				return seams.Place{}, err
			}

			// No home file is not a failure: the defaults apply, as they
			// would on switching.
			return placeOf(e.Locate(ctx, dir), homeFileIn(e.Home)), nil
		},
		Subdirectories: workdirs.List,
		Worktrees:      e.worktreesOf(where),
		ChooseFolder:   e.folderDialog(),
	}
}

// folderDialog opens the folder dialog the desktop offers, or is nil where
// it offers none.
func (e Environment) folderDialog() func(ctx context.Context) (string, error) {
	dialog, found := e.FolderDialog.Find()
	if !found {
		return nil
	}

	return dialog.Choose
}

// worktreesOf reads the working trees of the repository where is in, or is
// nil outside one. git never marks a locked worktree prunable, as one on a
// drive since unmounted is, so a locked one's directory is looked for, and one
// not there reads as gone.
func (e Environment) worktreesOf(where Workspace) func(context.Context) ([]gitrepo.Worktree, error) {
	if !where.Repository {
		return nil
	}

	return func(ctx context.Context) ([]gitrepo.Worktree, error) {
		worktrees, err := gitrepo.At(e.git, where.Root).Worktrees(ctx)

		for at, worktree := range worktrees {
			if worktree.Locked && !worktree.Missing {
				worktrees[at].Missing = workdirs.Check(worktree.Dir) != nil
			}
		}

		return worktrees, err
	}
}

// placeOf is a workspace as a surface reads it, with the home file at path,
// "" for none, and the key of the section of it that applies there.
func placeOf(where Workspace, path string) seams.Place {
	root := ""
	if where.Repository {
		root = where.Root
	}

	remote, _ := parsedRemote(where)
	key, _ := where.SettingsKey()

	return seams.Place{
		Dir: where.Dir, Root: root, Remote: remote, Base: forkBase(where), Config: path, RepositoryKey: key,
	}
}

// homeFileIn is the home file in home, or "" where there is none.
func homeFileIn(home string) string {
	path := config.HomePath(home)

	// No home directory names no path, which os.Stat refuses like any other.
	_, err := os.Stat(path)
	if err != nil {
		return ""
	}

	return path
}

// SettingsKey is the key of the home file's section for the repository where
// is in: the base remote's host and path, upstream's in a fork's clone, so a
// fork's clone and a direct one share the section; the host lowercased and
// without a port, so an ssh clone and an https one agree. There is none, and
// false, outside a repository or where the base remote names no repository
// on a forge, as a local path does.
func (w Workspace) SettingsKey() (config.RepoKey, bool) {
	if !w.Repository || w.Base.URL == "" {
		return "", false
	}

	repo, err := forge.ParseRemote(w.Base.URL)
	if err != nil {
		return "", false
	}

	key, err := config.RepositoryKey(forge.Hostname(repo.Host), repo.Path)

	return key, err == nil
}

// forkBase is the base remote's host and path when it is not origin, and zero
// when it is, or names no repository.
func forkBase(where Workspace) forge.Repo {
	if where.Base.Name == gitrepo.DefaultRemote {
		return forge.Repo{}
	}

	base, err := forge.ParseRemote(where.Base.URL)
	if err != nil {
		return forge.Repo{}
	}

	return base
}

// readsAtOnce is how many repositories the Summary reads side by side: enough
// that one slow favorite does not hold the rest back, few enough not to crowd
// the machine. Reading eight repositories four at a time took a quarter of
// the time reading them one by one did.
const readsAtOnce = 4

// yourCommits reads the commits you wrote in the repository where is in and in
// every favorite that is a repository, each repository once, however many of
// its directories are favorites, side by side and listed in that order. A
// repository is named only when more than one is read. With none, where is
// read regardless, so git says why there is nothing to read.
func (e Environment) yourCommits(
	where Workspace, favorites func(context.Context) ([]string, error),
) func(ctx context.Context, start, end time.Time) []loop.RepositoryCommits {
	return func(ctx context.Context, start, end time.Time) []loop.RepositoryCommits {
		repositories := e.commitRepositories(ctx, where, favorites)
		if len(repositories) == 0 {
			repositories = []Workspace{where}
		}

		names := distinctNames(repositories)
		read := make([]loop.RepositoryCommits, len(repositories))

		eachAtOnce(len(repositories), func(at int) {
			commits, err := gitrepo.At(e.git, repositories[at].Root).CommitsBetween(ctx, start, end)
			read[at] = loop.RepositoryCommits{Repository: names[at], Commits: commits, Failed: err}
		})

		return read
	}
}

// commitRepositories is the repository where is in, when it is in one, then
// each favorite's that is not already listed, in that order. Repositories are
// told apart by the git directory their worktrees share, since each worktree
// has a root of its own. A favorites list that cannot be read reads as none:
// the Repositories pane says why, and the commits here are still yours to see.
func (e Environment) commitRepositories(
	ctx context.Context, where Workspace, favorites func(context.Context) ([]string, error),
) []Workspace {
	dirs, _ := favorites(ctx)
	candidates := make([]Workspace, 1+len(dirs))
	shared := make([]string, len(candidates))

	eachAtOnce(len(candidates), func(candidate int) {
		candidates[candidate] = where
		if candidate > 0 {
			candidates[candidate] = e.Locate(ctx, dirs[candidate-1])
		}

		shared[candidate] = e.sharedDir(ctx, candidates[candidate])
	})

	var repositories []Workspace

	seen := map[string]bool{}

	for at, candidate := range candidates {
		if candidate.Repository && !seen[shared[at]] {
			seen[shared[at]] = true

			repositories = append(repositories, candidate)
		}
	}

	return repositories
}

// sharedDir is the git directory a repository's worktrees share, or its root
// when that cannot be read, and "" outside a repository.
func (e Environment) sharedDir(ctx context.Context, candidate Workspace) string {
	if !candidate.Repository {
		return ""
	}

	shared, err := gitrepo.At(e.git, candidate.Root).SharedDir(ctx)
	if err != nil {
		return candidate.Root
	}

	return shared
}

// eachAtOnce runs each for every index below count, readsAtOnce at a time,
// and returns once all have run. Each writes only its own index.
//
// Its goroutines are the one written exception scripts/check-goroutines.sh
// makes outside internal/proc: every read runs git, and one after another the
// Repositories pane would wait on them all.
func eachAtOnce(count int, each func(index int)) {
	var running sync.WaitGroup

	slots := make(chan struct{}, readsAtOnce)

	for at := range count {
		running.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()

			each(at)
		})
	}

	running.Wait()
}

// distinctNames names each repository read so no two read alike: by Name,
// unless that is another's too, when each that clashes is named by as much of
// the end of its root as tells them apart, marked as a directory so it never
// passes for a forge repository — …/work/api beside …/oss/api. Every name is
// sanitized before it is compared. With one repository, none is named.
func distinctNames(repositories []Workspace) []string {
	names := make([]string, len(repositories))
	if len(repositories) <= 1 {
		return names
	}

	ends := make([][]string, len(repositories))
	deepest := 0

	for at, repository := range repositories {
		names[at] = sanitize.Line(repository.Name())
		ends[at] = sanitizedElements(repository.Root)
		deepest = max(deepest, len(ends[at]))
	}

	for count := 2; count <= deepest; count++ {
		for _, at := range clashing(names) {
			names[at] = "…/" + strings.Join(ends[at][max(0, len(ends[at])-count):], "/")
		}
	}

	return names
}

// sanitizedElements is root's path elements, each sanitized.
func sanitizedElements(root string) []string {
	elements := strings.FieldsFunc(root, func(r rune) bool { return r == '/' })
	for at, element := range elements {
		elements[at] = sanitize.Line(element)
	}

	return elements
}

// clashing is the index of every name another shares.
func clashing(names []string) []int {
	counts := map[string]int{}
	for _, name := range names {
		counts[name]++
	}

	var clashes []int

	for at, name := range names {
		if counts[name] > 1 {
			clashes = append(clashes, at)
		}
	}

	return clashes
}
