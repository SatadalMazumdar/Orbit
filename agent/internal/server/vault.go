// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/platform"
	"orbit/internal/vault"
)

// Orbit Notes (docs/NOTES.md): a vault of Markdown notes, files and databases. The same handlers serve the
// dashboard and paired devices (/api/vault, "files" permission) and Orbit's MCP server `Orbit mcp`
// (/api/x/v1/vault, agentlink.go). Sync between PCs is vault_sync.go.

type vaultState struct {
	mu      sync.Mutex
	v       *vault.Vault
	dir     string
	err     error
	peers   map[string]*vaultPeer // by device id (vault_sync.go)
	kick    chan string           // device id to pull from soon ("" = everyone)
	evMu    sync.Mutex
	evT     *time.Timer // debounces "vault" events and pokes
	evLocal bool        // a pending event includes a change made here (peers get poked)
}

func defaultVaultDir() string { return filepath.Join(platform.DocumentsDir(), "Orbit Vault") }

func (s *Server) vaultDir() string {
	if d := strings.TrimSpace(s.cfg.Get().Vault.Dir); d != "" {
		return d
	}
	if s.opt.VaultDir != "" {
		return s.opt.VaultDir
	}
	return defaultVaultDir()
}

// vaultOpen returns the vault, opening it (or the newly configured folder) on first use.
func (s *Server) vaultOpen() (*vault.Vault, error) {
	dir := s.vaultDir()
	st := &s.vlt
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.v != nil && st.dir == dir {
		return st.v, nil
	}
	v, err := vault.Open(dir)
	if err != nil && s.cfg.Get().Vault.Dir == "" && s.opt.VaultDir == "" {
		// Documents can be off limits (Windows "Controlled folder access" blocks apps it doesn't know): the vault
		// goes to the home folder instead, remembered so it never moves by itself.
		if home, herr := os.UserHomeDir(); herr == nil {
			alt := filepath.Join(home, "Orbit Vault")
			if v2, err2 := vault.Open(alt); err2 == nil {
				logf("notes: can't use %s (%v); the vault is at %s", dir, err, alt)
				v, err, dir = v2, nil, alt
				_, _ = s.cfg.Update(func(c *config.Config) error { c.Vault.Dir = alt; return nil })
			}
		}
	}
	if err != nil {
		if st.err == nil || st.err.Error() != err.Error() {
			logf("notes: can't open the vault at %s: %v", dir, err)
		}
		st.err = err
		return nil, err
	}
	fresh := len(v.List()) == 0
	if fresh {
		seedVault(v)
	}
	v.CleanTemp()
	v.OnWrite(func(string) { s.vaultChanged(true) })
	st.v, st.dir, st.err = v, s.vaultDir(), nil
	st.peers = nil // sync state belongs to the vault (vault_sync.go keys it by vault id)
	logf("notes: vault at %s", dir)
	return v, nil
}

func seedVault(v *vault.Vault) {
	for _, d := range []string{"Inbox", "Files", "Databases"} {
		_ = v.Mkdir(d)
	}
	_, _ = v.Write("Welcome.md", "# Welcome to Orbit Notes\n\n"+
		"Your notes live as plain Markdown files in this folder, on every PC you paired. You can open the same folder in Obsidian too.\n\n"+
		"- **Inbox/** — quick captures, from you or your AI agents\n"+
		"- **Files/** — anything you put here is on all your PCs, and your phones can open it\n"+
		"- **Databases/** — tables of notes (tasks, reading list, contacts…) that you and your agents can query\n"+
		"- **Agents/Reports/** — what your AI agents report when they finish\n\n"+
		"Link notes with `[[Note name]]`, tag them with `#tag`, and add properties at the top between two `---` lines. "+
		"Drop a folder, files or a Notion / Obsidian export `.zip` here to import them.\n\n"+
		"AI agents (Claude Code, Codex…) reach this vault through `Orbit mcp`: they search, read and write notes, query databases, "+
		"ask you questions and send reports. Ask yours to \"save this to my Orbit notes\".\n", vault.IfNew)
	_, _ = v.CreateDB("Databases/Tasks", vault.Schema{Name: "Tasks", Description: "Things to do",
		Fields: []vault.Field{{Name: "status", Type: vault.FSelect, Options: []string{"todo", "doing", "done"}},
			{Name: "due", Type: vault.FDate}, {Name: "priority", Type: vault.FNumber}}})
}

// vaultChanged tells the dashboard (and, when local, the peers) that the vault changed; debounced.
func (s *Server) vaultChanged(local bool) {
	st := &s.vlt
	st.evMu.Lock()
	defer st.evMu.Unlock()
	if st.evT != nil {
		st.evT.Stop()
	}
	st.evLocal = st.evLocal || local
	st.evT = time.AfterFunc(400*time.Millisecond, func() {
		st.evMu.Lock()
		poke := st.evLocal
		st.evLocal = false
		st.evMu.Unlock()
		s.events.PublishPerm("vault", auth.PermFiles, nil)
		if poke {
			s.vaultPokePeers()
		}
	})
}

// ---- routes -------------------------------------------------------------------------------------------------

func init() { extraRoutes = append(extraRoutes, (*Server).vaultRoutes) }

type vaultRoute struct {
	method, path string
	h            http.HandlerFunc
}

func (s *Server) vaultRoutes() {
	routes := []vaultRoute{
		{"GET", "", s.vaultInfo},
		{"GET", "/tree", s.vaultTree},
		{"GET", "/note", s.vaultReadNote},
		{"PUT", "/note", s.vaultWriteNote},
		{"POST", "/append", s.vaultAppend},
		{"PATCH", "/props", s.vaultProps},
		{"POST", "/folder", s.vaultFolder},
		{"POST", "/move", s.vaultMove},
		{"DELETE", "/entry", s.vaultDelete},
		{"GET", "/search", s.vaultSearch},
		{"GET", "/tags", s.vaultTags},
		{"GET", "/recent", s.vaultRecent},
		{"GET", "/file", s.vaultGetFile},
		{"PUT", "/file", s.vaultPutFile},
		{"POST", "/upload", s.vaultUpload},
		{"POST", "/import", s.vaultImport},
		{"GET", "/dbs", s.vaultDBs},
		{"POST", "/dbs", s.vaultCreateDB},
		{"POST", "/query", s.vaultQuery},
		{"POST", "/rows", s.vaultAddRow},
	}
	for _, rt := range routes {
		s.mux.Handle(rt.method+" /api/vault"+rt.path, s.vaultDev(rt.h))
		s.mux.Handle(rt.method+" /api/x/v1/vault"+rt.path, s.linkAuth(rt.h)) // Orbit's MCP server (agentlink.go)
	}
	s.mux.Handle("GET /api/vault/settings", s.localOnly(s.vaultGetSettings))
	s.mux.Handle("PUT /api/vault/settings", s.localOnly(s.vaultPutSettings))
	s.mux.Handle("POST /api/vault/sync", s.localOnly(s.vaultSyncNow))
	s.mux.Handle("GET /api/vault/sync/manifest", s.vaultPC(s.vaultManifest))
	s.mux.Handle("POST /api/vault/sync/poke", s.vaultPC(s.vaultPoke))
}

// noteWritten answers a write route with the note as it is now.
func noteWritten(w http.ResponseWriter, _ *http.Request, n vault.Note) {
	writeJSON(w, http.StatusOK, n)
}

// vaultDev: the dashboard, or a paired device whose "files" permission is allow. "ask" isn't prompted: phones
// and PCs read the vault in the background.
func (s *Server) vaultDev(h http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.authenticate(w, r, false)
		if !ok {
			return
		}
		if p.Can(auth.PermFiles) != auth.Allow {
			writeErr(w, http.StatusForbidden, permMessage(p, auth.PermFiles))
			return
		}
		h(w, r.WithContext(auth.WithPeer(r.Context(), p)))
	})
}

// vaultPC: a paired PC (sync), files allowed.
func (s *Server) vaultPC(h http.HandlerFunc) http.Handler {
	return s.vaultDev(func(w http.ResponseWriter, r *http.Request) {
		if p := auth.FromContext(r.Context()); p == nil || p.Local || !auth.IsPC(p.Kind) {
			writeErr(w, http.StatusForbidden, "only paired PCs sync notes")
			return
		}
		h(w, r)
	})
}

// vaultBodyLimit is the request body limit of vault routes (Handler); 0 = not a vault upload.
func vaultBodyLimit(r *http.Request) int64 {
	p := r.URL.Path
	if p == "/api/x/v1/agent/messages" { // reports (agentmsg.go)
		return 2 * agentMaxBody
	}
	if strings.HasPrefix(p, "/api/x/v1/vault") { // the agents' mount: same limits
		p = "/api" + strings.TrimPrefix(p, "/api/x/v1")
	}
	switch {
	case (p == "/api/vault/file" && r.Method == http.MethodPut) || (p == "/api/vault/upload" || p == "/api/vault/import") && r.Method == http.MethodPost:
		return vault.MaxFile
	case p == "/api/vault/note" || p == "/api/vault/append" || p == "/api/vault/props" || p == "/api/vault/rows":
		return 3 * vault.MaxNote // JSON escaping
	}
	return 0
}

// vaultOr writes the vault error, or returns the vault.
func (s *Server) vaultOr(w http.ResponseWriter) *vault.Vault {
	v, err := s.vaultOpen()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, "the notes folder can't be opened: "+err.Error())
		return nil
	}
	return v
}

func vaultErr(w http.ResponseWriter, err error) {
	var se *json.SyntaxError
	switch {
	case errors.Is(err, vault.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not found")
	case errors.Is(err, vault.ErrConflict):
		writeErr(w, http.StatusConflict, "it changed since you read it — read it again")
	case errors.Is(err, vault.ErrExists):
		writeErr(w, http.StatusConflict, "that name is taken")
	case errors.Is(err, vault.ErrTooBig):
		writeErr(w, http.StatusRequestEntityTooLarge, "too big")
	case errors.Is(err, vault.ErrBadPath):
		writeErr(w, http.StatusBadRequest, "invalid path (use a/b/name.md; no names starting with \".\", no : * ? \" < > |)")
	case errors.Is(err, vault.ErrIsDir):
		writeErr(w, http.StatusBadRequest, "that is a folder")
	case errors.Is(err, vault.ErrNotNote):
		writeErr(w, http.StatusBadRequest, "not a note: notes end in .md (other files: /file)")
	case errors.As(err, &se):
		writeErr(w, http.StatusBadRequest, "invalid JSON")
	default:
		var mb *http.MaxBytesError
		if errors.As(err, &mb) {
			writeErr(w, http.StatusRequestEntityTooLarge, "too big")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
	}
}

func qpath(r *http.Request) string { return r.URL.Query().Get("path") }

func (s *Server) vaultInfo(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	notes, files, folders, size := v.Stats()
	out := map[string]any{"id": v.ID(), "notes": notes, "files": files, "folders": folders, "bytes": size,
		"sync": s.vaultSyncStatus()}
	if p := auth.FromContext(r.Context()); p != nil && p.Local {
		out["root"] = v.Root() // the folder on this PC: the dashboard only
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) vaultTree(w http.ResponseWriter, r *http.Request) {
	if v := s.vaultOr(w); v != nil {
		writeJSON(w, http.StatusOK, map[string]any{"entries": v.List()})
	}
}

func (s *Server) vaultReadNote(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	n, err := v.Read(qpath(r))
	if err != nil {
		vaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) vaultWriteNote(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	var in struct {
		Content *string `json:"content"`
		IfHash  string  `json:"ifHash"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.Content == nil {
		if err == nil {
			err = errors.New("content is required")
		}
		vaultErr(w, err)
		return
	}
	n, err := v.Write(qpath(r), *in.Content, in.IfHash)
	if err != nil {
		vaultErr(w, err)
		return
	}
	noteWritten(w, r, n)
}

func (s *Server) vaultAppend(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		vaultErr(w, err)
		return
	}
	if strings.TrimSpace(in.Text) == "" {
		writeErr(w, http.StatusBadRequest, "text is required")
		return
	}
	n, err := v.Append(qpath(r), in.Text)
	if err != nil {
		vaultErr(w, err)
		return
	}
	noteWritten(w, r, n)
}

func (s *Server) vaultProps(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	var in struct {
		Props  map[string]any `json:"props"`
		Body   *string        `json:"body"`
		IfHash string         `json:"ifHash"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		vaultErr(w, err)
		return
	}
	n, err := v.UpdateRow(qpath(r), in.Props, in.Body, in.IfHash)
	if err != nil {
		vaultErr(w, err)
		return
	}
	noteWritten(w, r, n)
}

func (s *Server) vaultFolder(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	if err := v.Mkdir(qpath(r)); err != nil {
		vaultErr(w, err)
		return
	}
	ok(w)
}

func (s *Server) vaultMove(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	var in struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		vaultErr(w, err)
		return
	}
	if err := v.Move(in.From, in.To); err != nil {
		vaultErr(w, err)
		return
	}
	ok(w)
}

func (s *Server) vaultDelete(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	if err := v.Delete(qpath(r)); err != nil {
		vaultErr(w, err)
		return
	}
	ok(w)
}

func qint(r *http.Request, k string, def int) int {
	if n, err := strconv.Atoi(r.URL.Query().Get(k)); err == nil {
		return n
	}
	return def
}

func (s *Server) vaultSearch(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	q := r.URL.Query()
	hits := v.Search(q.Get("q"), vault.SearchOpts{Limit: qint(r, "limit", 20), Notes: truthy(q.Get("notes"))})
	writeJSON(w, http.StatusOK, map[string]any{"hits": hits})
}

func (s *Server) vaultTags(w http.ResponseWriter, r *http.Request) {
	if v := s.vaultOr(w); v != nil {
		writeJSON(w, http.StatusOK, map[string]any{"tags": v.Tags()})
	}
}

func (s *Server) vaultRecent(w http.ResponseWriter, r *http.Request) {
	if v := s.vaultOr(w); v != nil {
		writeJSON(w, http.StatusOK, map[string]any{"hits": v.Recent(qint(r, "limit", 20))})
	}
}

// inlineTypes are shown in the browser rather than downloaded (never HTML or SVG: they could run script).
func inlineType(ct string) bool {
	switch {
	case strings.HasPrefix(ct, "image/") && ct != "image/svg+xml":
		return true
	case strings.HasPrefix(ct, "audio/"), strings.HasPrefix(ct, "video/"), ct == "application/pdf", ct == "text/plain":
		return true
	}
	return false
}

func fileType(p string) string {
	switch ext := strings.ToLower(path.Ext(p)); ext {
	case ".md", ".txt", ".log", ".csv", ".json", ".yaml", ".yml", ".ts", ".go", ".py", ".js", ".css":
		return "text/plain"
	case ".html", ".htm", ".svg", ".xml", ".xhtml":
		return "application/octet-stream"
	default:
		if t := mime.TypeByExtension(ext); t != "" {
			t, _, _ = strings.Cut(t, ";")
			return t
		}
	}
	return "application/octet-stream"
}

func (s *Server) vaultGetFile(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	f, e, err := v.OpenFile(qpath(r))
	if err != nil {
		vaultErr(w, err)
		return
	}
	defer f.Close()
	longTransfer(w)
	ct := fileType(e.Path)
	h := w.Header()
	if ct == "text/plain" {
		h.Set("Content-Type", "text/plain; charset=utf-8")
	} else {
		h.Set("Content-Type", ct)
	}
	disp := "attachment"
	if inlineType(ct) && !truthy(r.URL.Query().Get("download")) {
		disp = "inline"
	}
	h.Set("Content-Disposition", disp+"; filename*=UTF-8''"+url.PathEscape(path.Base(e.Path)))
	h.Set("Cache-Control", "no-store")
	http.ServeContent(w, r, "", time.UnixMilli(e.Mtime), f)
}

func (s *Server) vaultPutFile(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	longTransfer(w)
	e, err := v.PutFile(qpath(r), r.Body, truthy(r.URL.Query().Get("ifNew")))
	if err != nil {
		vaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) vaultUpload(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	name, err := url.PathUnescape(r.Header.Get(nameHeader))
	if err != nil || strings.TrimSpace(name) == "" {
		writeErr(w, http.StatusBadRequest, "missing "+nameHeader)
		return
	}
	rel := vault.ImportName(name) // a relative path keeps its folders (bulk import of a folder)
	if rel == "" {
		writeErr(w, http.StatusBadRequest, "that file name can't be stored (hidden or invalid)")
		return
	}
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "Files"
	}
	folder, err = vault.CleanPath(folder)
	if err != nil {
		vaultErr(w, err)
		return
	}
	p, err := v.FreeName(strings.TrimPrefix(folder+"/"+rel, "/"))
	if err != nil {
		vaultErr(w, err)
		return
	}
	longTransfer(w)
	e, err := v.PutFile(p, r.Body, true)
	if err != nil {
		vaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, e)
}

func (s *Server) vaultDBs(w http.ResponseWriter, r *http.Request) {
	if v := s.vaultOr(w); v != nil {
		writeJSON(w, http.StatusOK, map[string]any{"dbs": v.DBs()})
	}
}

func (s *Server) vaultCreateDB(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	var in struct {
		Path string `json:"path"`
		vault.Schema
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		vaultErr(w, err)
		return
	}
	if strings.TrimSpace(in.Path) == "" {
		in.Path = "Databases/" + vault.SafeName(in.Name)
	}
	d, err := v.CreateDB(in.Path, in.Schema)
	if err != nil {
		vaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) vaultQuery(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	var in struct {
		Path string `json:"path"`
		vault.Query
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		vaultErr(w, err)
		return
	}
	rows, err := v.QueryDB(in.Path, in.Query)
	if err != nil {
		vaultErr(w, err)
		return
	}
	out := map[string]any{"rows": rows}
	if d, err := v.DB(in.Path); err == nil {
		out["db"] = d
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) vaultAddRow(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	var in struct {
		DB    string         `json:"db"`
		Title string         `json:"title"`
		Props map[string]any `json:"props"`
		Body  string         `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		vaultErr(w, err)
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		writeErr(w, http.StatusBadRequest, "title is required")
		return
	}
	n, err := v.AddRow(in.DB, in.Title, in.Props, in.Body)
	if err != nil {
		vaultErr(w, err)
		return
	}
	noteWritten(w, r, n)
}

// ---- settings (dashboard) -----------------------------------------------------------------------------------

func (s *Server) vaultSettings() map[string]any {
	c := s.cfg.Get().Vault
	drives := googleDrives()
	drive := ""
	if len(drives) > 0 {
		drive = drives[0]
	}
	return map[string]any{"dir": s.vaultDir(), "defaultDir": defaultVaultDir(), "custom": c.Dir != "", "sync": !c.SyncOff,
		"drive": drive, "inDrive": inGoogleDrive(s.vaultDir(), drives)}
}

func (s *Server) vaultGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.vaultSettings())
}

func (s *Server) vaultPutSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Dir  *string `json:"dir"`
		Sync *bool   `json:"sync"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Dir != nil {
		d := strings.TrimSpace(*in.Dir)
		if d != "" && !filepath.IsAbs(d) {
			writeErr(w, http.StatusBadRequest, "choose a full folder path")
			return
		}
		if d != "" {
			d = filepath.Clean(d)
			if err := vaultDirOK(d); err != nil {
				writeErr(w, http.StatusBadRequest, err.Error())
				return
			}
			if _, err := vault.Open(d); err != nil {
				writeErr(w, http.StatusBadRequest, "can't use that folder: "+err.Error())
				return
			}
		}
		if filepath.Clean(d) == filepath.Clean(defaultVaultDir()) {
			d = ""
		}
		*in.Dir = d
	}
	_, err := s.cfg.Update(func(c *config.Config) error {
		if in.Dir != nil {
			c.Vault.Dir = *in.Dir
		}
		if in.Sync != nil {
			c.Vault.SyncOff = !*in.Sync
		}
		return nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.vaultOpen(); err == nil {
		s.vaultChanged(false)
		s.vaultKick("")
	}
	writeJSON(w, http.StatusOK, s.vaultSettings())
}

// vaultDirOK refuses folders that would share far more than notes with every paired PC: a drive's root, the home
// folder or anything above it.
func vaultDirOK(d string) error {
	if filepath.Dir(d) == d {
		return errors.New("choose a folder, not a whole drive")
	}
	if home, err := os.UserHomeDir(); err == nil {
		rel, err := filepath.Rel(d, home)
		if err == nil && (rel == "." || !strings.HasPrefix(rel, "..")) {
			return errors.New("choose a folder inside your home folder, not the home folder itself or above it")
		}
	}
	return nil
}

// vaultImport: POST /api/vault/import?folder= with a .zip → unpacked under folder (bulk import, docs/NOTES.md 3).
func (s *Server) vaultImport(w http.ResponseWriter, r *http.Request) {
	v := s.vaultOr(w)
	if v == nil {
		return
	}
	folder := r.URL.Query().Get("folder")
	if strings.TrimSpace(folder) == "" {
		folder = "Imported/" + s.opt.Now().Format("2006-01-02 1504")
	}
	longTransfer(w)
	tmp, err := os.CreateTemp("", "orbit-import-*.zip")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.Remove(tmp.Name())
	defer tmp.Close()
	n, err := io.Copy(tmp, r.Body)
	if err != nil {
		vaultErr(w, err)
		return
	}
	res, err := v.ImportZip(tmp, n, folder)
	if err != nil {
		vaultErr(w, err)
		return
	}
	logf("notes: imported %d file(s) into %s (%d skipped)", res.Imported, res.Folder, len(res.Skipped))
	writeJSON(w, http.StatusOK, res)
}
