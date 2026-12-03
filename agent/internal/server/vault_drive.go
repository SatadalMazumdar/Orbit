// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"orbit/internal/config"
	"orbit/internal/vault"
)

// Orbit Notes in Google Drive (docs/NOTES.md 7): with Google Drive for desktop signed in, the vault can live in
// "My Drive/Orbit Vault". Drive then backs it up, keeps versions, and lets AI apps with a Google Drive connector
// read it. PCs whose vaults are the same Drive folder are kept in sync by Drive; Orbit's own sync skips them.

const driveVaultName = "Orbit Vault"

// googleDrives lists the "My Drive" folders of Google Drive for desktop on this computer (a variable for tests).
var googleDrives = func() []string {
	var out []string
	add := func(p string) {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			out = append(out, p)
		}
	}
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "windows":
		add(`G:\My Drive`) // Drive's default letter first
		for c := 'D'; c <= 'Z'; c++ {
			if c != 'G' {
				add(string(c) + `:\My Drive`)
			}
		}
		if home != "" {
			add(filepath.Join(home, "My Drive")) // "mirror files" mode
		}
	case "darwin":
		if m, _ := filepath.Glob(filepath.Join(home, "Library", "CloudStorage", "GoogleDrive-*", "My Drive")); len(m) > 0 {
			for _, p := range m {
				add(p)
			}
		}
		add(filepath.Join(home, "Google Drive", "My Drive"))
	default:
		if home != "" {
			add(filepath.Join(home, "Google Drive", "My Drive"))
		}
	}
	return out
}

// inGoogleDrive reports whether dir lies inside one of drives.
func inGoogleDrive(dir string, drives []string) bool {
	for _, d := range drives {
		if rel, err := filepath.Rel(d, dir); err == nil && !strings.HasPrefix(rel, "..") {
			return true
		}
	}
	return false
}

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("POST /api/vault/relocate", s.localOnly(s.vaultRelocate))
	})
}

type relocateResult struct {
	Dir       string `json:"dir"`
	Copied    int    `json:"copied"`
	Same      int    `json:"same"`      // already there with the same content
	Conflicts int    `json:"conflicts"` // there with other content: this PC's copy kept beside it
	Failed    int    `json:"failed"`
}

// vaultRelocate: POST /api/vault/relocate {dir?, drive?: true} → copies every note and file of the vault into dir
// (drive: My Drive/Orbit Vault) and makes it the vault. Nothing there is overwritten; the old folder stays as it is.
func (s *Server) vaultRelocate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dir   string `json:"dir"`
		Drive bool   `json:"drive"`
	}
	if !decode(w, r, &in) {
		return
	}
	dst := strings.TrimSpace(in.Dir)
	if in.Drive {
		ds := googleDrives()
		if len(ds) == 0 {
			writeErr(w, http.StatusConflict, "Google Drive isn't on this PC: install Google Drive for desktop and sign in, then try again")
			return
		}
		dst = filepath.Join(ds[0], driveVaultName)
	}
	if dst == "" || !filepath.IsAbs(dst) {
		writeErr(w, http.StatusBadRequest, "choose a full folder path")
		return
	}
	dst = filepath.Clean(dst)
	if err := vaultDirOK(dst); err != nil && !in.Drive {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	src, err := s.vaultOpen()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err.Error())
		return
	}
	if filepath.Clean(src.Root()) == dst {
		writeJSON(w, http.StatusOK, relocateResult{Dir: dst})
		return
	}
	if rel, err := filepath.Rel(src.Root(), dst); err == nil && !strings.HasPrefix(rel, "..") {
		writeErr(w, http.StatusBadRequest, "the new folder can't be inside the vault")
		return
	}
	to, err := vault.Open(dst)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "can't use "+dst+": "+err.Error())
		return
	}
	longTransfer(w)
	res := relocateResult{Dir: dst}
	have := map[string]string{}
	files, _ := to.Manifest()
	for _, f := range files {
		have[f.Path] = f.Hash
	}
	mine, _ := src.Manifest()
	for _, e := range src.List() {
		if e.Kind == "folder" {
			_ = to.Mkdir(e.Path)
		}
	}
	who := s.cfg.Get().Name
	for _, f := range mine {
		p := f.Path
		if h, ok := have[p]; ok {
			if h == f.Hash {
				res.Same++
				continue
			}
			var err error
			if p, err = to.FreeName(vault.ConflictName(p, who, time.Now())); err != nil {
				res.Failed++
				continue
			}
			res.Conflicts++
		}
		rd, _, err := src.OpenFile(f.Path)
		if err != nil {
			res.Failed++
			continue
		}
		_, err = to.PutFile(p, rd, true)
		rd.Close()
		if err != nil && !errors.Is(err, fs.ErrExist) {
			logf("notes: copying %s to %s: %v", f.Path, dst, err)
			res.Failed++
			continue
		}
		if _, ok := have[f.Path]; !ok {
			res.Copied++
		}
	}
	if res.Failed > 0 {
		writeErr(w, http.StatusInternalServerError, "some files couldn't be copied; the vault stays where it is")
		return
	}
	if _, err := s.cfg.Update(func(c *config.Config) error { c.Vault.Dir = dst; return nil }); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.vaultOpen(); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	logf("notes: vault moved to %s (%d copied, %d already there, %d conflicts)", dst, res.Copied, res.Same, res.Conflicts)
	s.vaultChanged(true)
	s.vaultKick("")
	writeJSON(w, http.StatusOK, res)
}
