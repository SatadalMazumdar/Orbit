// SPDX-License-Identifier: GPL-3.0-or-later

package vault

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Sync between paired PCs (docs/NOTES.md 4). Each PC pulls from each peer: it compares the peer's manifest with its
// own files and with the base (what both had after their last sync), takes the peer's changes and leaves its own
// for the peer to pull. Both sides decide a conflict the same way (the newer change wins, the other is kept as a
// "conflict" copy on the side that had it), so they converge without talking about it.

// FileState is one file of a manifest.
type FileState struct {
	Path  string `json:"path"`
	Hash  string `json:"hash"`
	Size  int64  `json:"size"`
	Mtime int64  `json:"mtime"` // unix ms
}

// Manifest lists every file with its hash, and a tag that changes whenever any file does. Files not hashed yet
// are hashed without holding the vault (a big file mustn't stall notes).
func (v *Vault) Manifest() ([]FileState, string) {
	type todo struct {
		path  string
		size  int64
		mtime time.Time
	}
	v.mu.Lock()
	v.refresh()
	var need []todo
	for _, it := range v.items {
		if !it.dir && it.hash == "" {
			need = append(need, todo{it.path, it.size, it.mtime})
		}
	}
	v.mu.Unlock()
	for _, t := range need {
		fp := filepath.Join(v.root, filepath.FromSlash(t.path))
		h, err := hashFile(fp)
		if err != nil {
			continue
		}
		v.mu.Lock()
		if it := v.items[t.path]; it != nil && it.hash == "" && it.size == t.size && it.mtime.Equal(t.mtime) {
			if st, err := os.Lstat(fp); err == nil && st.Mode().IsRegular() && st.Size() == t.size && st.ModTime().Equal(t.mtime) {
				it.hash = h
			}
		}
		v.mu.Unlock()
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	out := make([]FileState, 0, len(v.items))
	for _, it := range v.items {
		if it.dir {
			continue
		}
		h := it.hash
		if h == "" {
			h = Unknown // changed meanwhile, or unreadable (locked): the path is left alone this time
		}
		out = append(out, FileState{Path: it.path, Hash: h, Size: it.size, Mtime: it.mtime.UnixMilli()})
	}
	slices.SortFunc(out, func(a, b FileState) int { return strings.Compare(a.Path, b.Path) })
	return out, fmt.Sprintf("%s-%s-%d", v.id[:8], v.nonce, v.gen)
}

// Unknown is a manifest hash Orbit couldn't compute: sync leaves the path alone until it can.
const Unknown = "?"

// Gen changes whenever the vault's contents do (as far as Orbit has seen).
func (v *Vault) Gen() uint64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	v.refresh()
	return v.gen
}

// Op kinds of a sync plan.
const (
	OpGet      = "get"      // download the peer's file
	OpDelete   = "delete"   // the peer deleted it: trash ours
	OpConflict = "conflict" // both changed and the peer's is newer: keep ours as a conflict copy, then download
)

// Op is one step of a sync plan. Local is the hash expected here when it runs ("" = no file); Base is what the
// base records for the path once it succeeded.
type Op struct {
	Kind   string    `json:"kind"`
	Path   string    `json:"path"`
	Local  string    `json:"local"`
	Remote FileState `json:"remote"`
	Base   string    `json:"base"`
}

// Plan compares local and remote (by path) with base (path → hash after the last sync). It returns the steps to
// take and the base for every path that needs no step; steps update the base themselves when they succeed.
func Plan(local, remote []FileState, base map[string]string) ([]Op, map[string]string) {
	L := map[string]FileState{}
	for _, f := range local {
		L[foldKey(f.Path)] = f
	}
	R := map[string]FileState{}
	for _, f := range remote {
		R[foldKey(f.Path)] = f
	}
	B := map[string]string{}
	for p, h := range base {
		B[foldKey(p)] = h
	}
	keys := map[string]bool{}
	for k := range L {
		keys[k] = true
	}
	for k := range R {
		keys[k] = true
	}
	for k := range B {
		keys[k] = true
	}
	var ops []Op
	nb := map[string]string{}
	for k := range keys {
		l, r, b := L[k], R[k], B[k]
		p := cmpOr(l.Path, r.Path, k)
		if l.Hash == Unknown || r.Hash == Unknown {
			if b != "" {
				nb[p] = b
			}
			continue
		}
		switch {
		case l.Hash == r.Hash: // same (or both gone)
			if l.Hash != "" {
				nb[p] = l.Hash
			}
		case r.Hash == b: // only this side changed: the peer pulls it
			if b != "" {
				nb[p] = b
			}
		case l.Hash == b: // only the peer changed
			if r.Hash == "" {
				ops = append(ops, Op{Kind: OpDelete, Path: p, Local: l.Hash})
			} else {
				ops = append(ops, Op{Kind: OpGet, Path: r.Path, Local: l.Hash, Remote: r, Base: r.Hash})
			}
		case r.Hash == "": // changed here, deleted there: keep ours (the peer takes it back)
			if b != "" {
				nb[p] = b
			}
		case l.Hash == "": // deleted here, changed there: take theirs
			ops = append(ops, Op{Kind: OpGet, Path: r.Path, Remote: r, Base: r.Hash})
		case remoteWins(l, r): // both changed: the newer wins
			ops = append(ops, Op{Kind: OpConflict, Path: l.Path, Local: l.Hash, Remote: r, Base: r.Hash})
		default: // ours wins: unchanged until the peer takes it
			if b != "" {
				nb[p] = b
			}
		}
	}
	slices.SortFunc(ops, func(a, b Op) int { return strings.Compare(a.Path, b.Path) })
	return ops, nb
}

func cmpOr(s ...string) string {
	for _, x := range s {
		if x != "" {
			return x
		}
	}
	return ""
}

// foldKey: paths are compared exactly (Linux can hold names that differ only in case).
func foldKey(p string) string { return p }

func remoteWins(l, r FileState) bool {
	if l.Mtime != r.Mtime {
		return r.Mtime > l.Mtime
	}
	return r.Hash > l.Hash
}

// ConflictName is where a losing version is kept: "dir/name (conflict 2026-11-14 1530 PC).ext".
func ConflictName(p, who string, at time.Time) string {
	ext := path.Ext(p)
	stem := strings.TrimSuffix(p, ext)
	who = SafeName(who)
	if len(who) > 30 {
		who = who[:30]
	}
	return fmt.Sprintf("%s (conflict %s %s)%s", stem, at.Format("2006-01-02 1504"), strings.TrimSpace(who), ext)
}

// Download receives a peer's file into a temp file inside the vault (.orbit/tmp, same volume, so applying it is
// a rename). It fails unless the bytes hash to want. The caller removes the file if it doesn't apply it.
func (v *Vault) Download(r io.Reader, want string) (string, error) {
	dir := filepath.Join(v.root, metaDir, "tmp")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "dl-*")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r, MaxFile+1))
	if err == nil && n > MaxFile {
		err = ErrTooBig
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && hex.EncodeToString(h.Sum(nil)) != want {
		err = errHash
	}
	if err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// CleanTemp removes leftover downloads (from a sync cut short).
func (v *Vault) CleanTemp() { os.RemoveAll(filepath.Join(v.root, metaDir, "tmp")) }

// ApplyGet moves a downloaded file (Download) to op.Path if the local file is still what the plan saw.
func (v *Vault) ApplyGet(op Op, tmp string) error {
	p, err := CleanPath(op.Path)
	if err != nil || p == "" {
		return ErrBadPath
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.refresh()
	v.restat(p)
	cur := ""
	if it := v.lookup(p); it != nil {
		if it.dir {
			return ErrIsDir
		}
		cur = v.hashOf(it)
		p = it.path
	}
	if cur != op.Local {
		return ErrConflict
	}
	return v.placeLocked(p, tmp, op.Remote.Mtime, op.Remote.Hash)
}

// ApplyConflict keeps the local version under a conflict name, then moves the downloaded peer version in place.
// It returns the conflict copy's path.
func (v *Vault) ApplyConflict(op Op, who, tmp string) (string, error) {
	p, err := CleanPath(op.Path)
	if err != nil || p == "" {
		return "", ErrBadPath
	}
	keep, err := v.FreeName(ConflictName(p, who, v.now()))
	if err != nil {
		return "", err
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.refresh()
	v.restat(p)
	it := v.lookup(p)
	if it == nil || it.dir || v.hashOf(it) != op.Local {
		return "", ErrConflict
	}
	p = it.path
	src, err := v.abs(p)
	var dst string
	if err == nil {
		dst, err = v.abs(keep)
	}
	if err == nil {
		if _, serr := os.Lstat(dst); serr == nil {
			err = ErrExists
		}
	}
	if err == nil {
		err = os.Rename(src, dst)
	}
	if err != nil {
		return "", err
	}
	delete(v.items, p)
	v.indexOne(keep, op.Local)
	return keep, v.placeLocked(p, tmp, op.Remote.Mtime, op.Remote.Hash)
}

// restat rereads p if the disk no longer matches the index (an edit since the last scan); v.mu is held.
func (v *Vault) restat(p string) {
	it := v.lookup(p)
	if it != nil {
		p = it.path
		if it.dir {
			return
		}
	}
	fp, err := v.abs(p)
	if err != nil {
		return
	}
	st, err := os.Stat(fp)
	switch {
	case err != nil && it == nil, err == nil && st.IsDir():
	case err != nil || it == nil || st.Size() != it.size || !st.ModTime().Equal(it.mtime):
		v.indexOne(p, "")
	}
}

// placeLocked renames tmp to p (with the peer's modification time when given) and indexes it; v.mu is held.
func (v *Vault) placeLocked(p, tmp string, mtimeMs int64, hash string) error {
	fp, err := v.abs(p)
	if err != nil {
		return err
	}
	if err := v.mkdirLocked(path.Dir(p)); err != nil {
		return err
	}
	if mtimeMs > 0 {
		t := time.UnixMilli(mtimeMs)
		_ = os.Chtimes(tmp, t, t)
	}
	if err := os.Rename(tmp, fp); err != nil {
		return err
	}
	v.indexOne(p, hash)
	return nil
}

// ApplyDelete trashes op.Path if it still has the content the plan saw.
func (v *Vault) ApplyDelete(op Op) error {
	p, err := CleanPath(op.Path)
	if err != nil || p == "" {
		return ErrBadPath
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	v.refresh()
	v.restat(p)
	err = v.deleteLocked(p, op.Local)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

var errHash = errors.New("the download doesn't match its hash")
