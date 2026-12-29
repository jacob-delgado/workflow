// Copyright 2026 Jacob Delgado
// SPDX-License-Identifier: Apache-2.0

package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// DataKind says what a database file holds: conveniences a session sees again,
// or what the user decided.
type DataKind string

// The kinds of database file the store keeps.
const (
	DataCache DataKind = "cache"
	DataKept  DataKind = "kept"
)

// CleanScope says how much a clean removes.
type CleanScope int

// The scopes of a clean: the cache alone, or the kept data too.
const (
	CleanCache CleanScope = iota
	CleanAll
)

// Consequence is what a clean of the scope takes with it, in the words every
// surface's last look warns with before anything is removed.
func (s CleanScope) Consequence() string {
	if s == CleanAll {
		return "Whom each code owner is on Slack, each repository's groups and your favorites go with it: " +
			"people and group associations will be asked again, and favorites marked again."
	}

	return "The last scope, what was announced and the cached issue lists are made again as you work."
}

// reaches reports whether a clean of the scope removes a file of kind: the
// cache's always, and the kept data's only with CleanAll.
func (s CleanScope) reaches(kind DataKind) bool {
	return s == CleanAll || kind == DataCache
}

// HumanBytes is a size in bytes, KiB or MiB, with one decimal past bytes: how
// every surface shows a database file's size.
func HumanBytes(size int64) string {
	const unit = 1024

	switch {
	case size < unit:
		return fmt.Sprintf("%d B", size)
	case size < unit*unit:
		return fmt.Sprintf("%.1f KiB", float64(size)/unit)
	default:
		return fmt.Sprintf("%.1f MiB", float64(size)/(unit*unit))
	}
}

// ErrCleanRefused reports a clean that would reach past the store's own plain
// files: a relative directory, or a symlink or directory where a database file
// belongs. Nothing is removed.
var ErrCleanRefused = errors.New("not the store's own files to clean")

// ErrNotCleaned reports a file a clean could not remove, as a directory the
// user may not write refuses.
var ErrNotCleaned = errors.New("could not remove a store file")

// Held is a count of one kind of thing a database file holds.
type Held struct {
	What  string
	Count int
}

// DataFile is one database file in the store directory: its name, its kind,
// its size with its write-ahead log and shared-memory companions, and what it
// holds, where that could be read.
type DataFile struct {
	Name  string
	Kind  DataKind
	Bytes int64
	Holds []Held
}

// heldTable is one table a summary counts: its name, what its rows are, and
// the query that counts them, written out whole so no SQL is built.
type heldTable struct {
	table string
	what  string
	count string
}

// database is one database file the store lists and cleans, what kind of
// data it holds, and the tables a summary counts in it.
type database struct {
	name   string
	kind   DataKind
	tables []heldTable
}

// databases are the store's database files a listing shows and a clean
// removes, the cache first: the one list both read, so a file is listed
// exactly where it is cleaned.
func databases() []database {
	return []database{
		{name: dbName, kind: DataCache, tables: []heldTable{
			{"scopes", "scopes", `SELECT COUNT(*) FROM scopes`},
			{"announces", "announcements", `SELECT COUNT(*) FROM announces WHERE released = 0`},
			{"issue_cache", "cached views", `SELECT COUNT(*) FROM issue_cache`},
			{"cached_issue", "cached issues", `SELECT COUNT(*) FROM cached_issue`},
		}},
		{name: keptName, kind: DataKept, tables: []heldTable{
			{"owner_decision", "owner decisions", `SELECT COUNT(*) FROM owner_decision`},
			{"owner_slack", "owners on Slack", `SELECT COUNT(*) FROM owner_slack`},
			{"owner_not_on_slack", "owners not on Slack", `SELECT COUNT(*) FROM owner_not_on_slack`},
			{"slack_entity", "Slack users and groups", `SELECT COUNT(*) FROM slack_entity`},
			{"repo_group", "repository groups", `SELECT COUNT(*) FROM repo_group`},
			{"repo_choice", "group choices", `SELECT COUNT(*) FROM repo_choice`},
			{"repo_choice_group", "chosen groups", `SELECT COUNT(*) FROM repo_choice_group`},
			{"favorite_dir", "favorite directories", `SELECT COUNT(*) FROM favorite_dir`},
		}},
	}
}

// Files lists the database files in dir, each with its size and what it holds,
// read without writing; a file not there is left out.
func Files(ctx context.Context, dir string) ([]DataFile, error) {
	var files []DataFile

	for _, each := range databases() {
		listed, err := filesOf(ctx, dir, each)
		if err != nil {
			return nil, err
		}

		files = append(files, listed...)
	}

	return files, nil
}

// filesOf lists one database, when its file is there. Each of its files is
// looked at in one pass, so a directory that cannot be read fails the listing
// once.
func filesOf(ctx context.Context, dir string, each database) ([]DataFile, error) {
	companions := companionsOf(filepath.Join(dir, each.name))

	sizes, err := sizesOf(companions)
	if err != nil {
		return nil, err
	}

	if _, there := sizes[companions[0]]; !there {
		return nil, nil
	}

	size := totalOf(sizes, companions)

	return []DataFile{{Name: each.name, Kind: each.kind, Bytes: size, Holds: summarize(ctx, dir, each)}}, nil
}

// sizesOf is the size of each of paths that is there, by its path.
func sizesOf(paths []string) (map[string]int64, error) {
	sizes := map[string]int64{}

	for _, each := range paths {
		info, err := os.Lstat(each)

		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, fmt.Errorf("reading the size of the store: %w", err)
		}

		sizes[each] = info.Size()
	}

	return sizes, nil
}

// totalOf is the size of those of paths that sizes holds.
func totalOf(sizes map[string]int64, paths []string) int64 {
	var total int64

	for _, each := range paths {
		total += sizes[each]
	}

	return total
}

// summarize counts what a database holds, best effort: a file that is not a
// database, or a table it lacks, is simply not counted, since a broken file is
// exactly what a clean is for and its listing must not fail.
func summarize(ctx context.Context, dir string, each database) []Held {
	reader := New(dir, ModeReadOnly).openAsItIs(each.name)
	defer func() { _ = reader.Close() }()

	var holds []Held

	for _, table := range each.tables {
		count, counted := countRows(ctx, reader, table)
		if counted {
			holds = append(holds, Held{What: table.what, Count: count})
		}
	}

	return holds
}

// countRows counts a table's rows, and reports false where it cannot.
func countRows(ctx context.Context, reader *sql.DB, table heldTable) (int, bool) {
	var present bool

	err := reader.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?)`, table.table).Scan(&present)
	if err != nil || !present {
		return 0, false
	}

	var count int

	err = reader.QueryRowContext(ctx, table.count).Scan(&count)
	if err != nil {
		return 0, false
	}

	return count, true
}

// Clean removes the cache's database from dir, with its companions, and with
// CleanAll the kept data's too. It refuses, removing nothing, a relative dir or
// anything but a plain file where a database file belongs. A file it cannot
// remove fails the clean, naming the first, while it goes on with the rest, so
// one file that stays leaves no more behind than it must.
func Clean(dir string, scope CleanScope) error {
	if !filepath.IsAbs(dir) {
		return ErrCleanRefused
	}

	present, err := filesToClean(dir, scope)
	if err != nil {
		return err
	}

	return removeEach(present)
}

// filesToClean is every file a clean of scope removes that is there, refusing
// one that is not a plain file.
func filesToClean(dir string, scope CleanScope) ([]string, error) {
	var present []string

	for _, each := range databases() {
		if !scope.reaches(each.kind) {
			continue
		}

		found, err := plainFilesAmong(companionsOf(filepath.Join(dir, each.name)))
		if err != nil {
			return nil, err
		}

		present = append(present, found...)
	}

	return present, nil
}

// plainFilesAmong is those of paths that are there, refusing one that is not a
// plain file.
func plainFilesAmong(paths []string) ([]string, error) {
	var present []string

	for _, path := range paths {
		info, err := os.Lstat(path)

		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return nil, fmt.Errorf("%w: %w", ErrNotCleaned, err)
		case !info.Mode().IsRegular():
			return nil, ErrCleanRefused
		}

		present = append(present, path)
	}

	return present, nil
}

// removeEach removes every one of paths it can, reporting the first it could
// not.
func removeEach(paths []string) error {
	var first error

	for _, path := range paths {
		err := os.Remove(path)
		if err != nil && first == nil {
			first = fmt.Errorf("%w: %w", ErrNotCleaned, err)
		}
	}

	return first
}

// companionsOf is a database's path with the write-ahead log and shared-memory
// files SQLite keeps beside it.
func companionsOf(path string) []string {
	// A clean removes the database before its log, holding no lock against a
	// live open, so a process opening the store in between can pair a fresh
	// database with the old log.
	return []string{path, path + "-wal", path + "-shm"}
}
