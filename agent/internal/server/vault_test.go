// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"orbit/internal/auth"
	"orbit/internal/config"
	"orbit/internal/model"
	"orbit/internal/registry"
	"orbit/internal/vault"
)

func vaultEnv(t *testing.T, mod func(*Options)) *env {
	t.Helper()
	dir := t.TempDir()
	return newEnv(t, func(o *Options, _ *registry.Options) {
		o.VaultDir = dir
		if mod != nil {
			mod(o)
		}
	})
}

func TestVaultDashboard(t *testing.T) {
	e := vaultEnv(t, nil)
	w := e.req("GET", "/api/vault/tree", local, testKey, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Welcome.md"`) || !strings.Contains(w.Body.String(), `"Databases/Tasks/_database.json"`) {
		t.Fatalf("seeded tree: %d %s", w.Code, w.Body)
	}
	w = e.req("PUT", "/api/vault/note?path="+url.QueryEscape("Inbox/Idea.md"), local, testKey, `{"content":"# Idea\nlink [[Welcome]] #idea","ifHash":"new"}`)
	if w.Code != 200 {
		t.Fatalf("write: %d %s", w.Code, w.Body)
	}
	var n struct {
		Hash  string
		Tags  []string
		Links []struct{ Target, Path string }
	}
	json.Unmarshal(w.Body.Bytes(), &n)
	if len(n.Tags) != 1 || n.Links[0].Path != "Welcome.md" {
		t.Fatalf("note %s", w.Body)
	}
	if w := e.req("PUT", "/api/vault/note?path=Inbox/Idea.md", local, testKey, `{"content":"x","ifHash":"stale"}`); w.Code != 409 {
		t.Fatalf("stale write: %d", w.Code)
	}
	if w := e.req("PUT", "/api/vault/note?path=../escape.md", local, testKey, `{"content":"x"}`); w.Code != 400 {
		t.Fatalf("escape: %d", w.Code)
	}
	if w := e.req("GET", "/api/vault/search?q=idea", local, testKey, ""); !strings.Contains(w.Body.String(), `"Inbox/Idea.md"`) {
		t.Fatalf("search: %s", w.Body)
	}
	if w := e.req("POST", "/api/vault/rows", local, testKey, `{"db":"Databases/Tasks","title":"Ship it","props":{"status":"doing","priority":"2"}}`); w.Code != 200 {
		t.Fatalf("row: %d %s", w.Code, w.Body)
	}
	w = e.req("POST", "/api/vault/query", local, testKey, `{"path":"Databases/Tasks","where":[{"field":"priority","op":"gte","value":2}]}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"Ship it"`) || !strings.Contains(w.Body.String(), `"db":{`) {
		t.Fatalf("query: %d %s", w.Code, w.Body)
	}
	// files: upload gets a free name; HTML is never shown inline
	up := func(name, body string) string {
		r := httptest.NewRequest("POST", "http://127.0.0.1:47800/api/vault/upload", strings.NewReader(body))
		r.RemoteAddr = local
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.session()})
		r.Header.Set(nameHeader, url.PathEscape(name))
		w := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("upload %s: %d %s", name, w.Code, w.Body)
		}
		var en struct{ Path string }
		json.Unmarshal(w.Body.Bytes(), &en)
		return en.Path
	}
	if p := up("photo.png", "png"); p != "Files/photo.png" {
		t.Fatal(p)
	}
	if p := up("photo.png", "png2"); p != "Files/photo 2.png" {
		t.Fatal(p)
	}
	up("page.html", "<script>alert(1)</script>")
	w = e.req("GET", "/api/vault/file?path=Files/page.html", local, testKey, "")
	if w.Code != 200 || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("html served as %q %q", w.Header().Get("Content-Type"), w.Header().Get("Content-Disposition"))
	}
	w = e.req("GET", "/api/vault/file?path=Files/photo.png", local, testKey, "")
	if w.Body.String() != "png" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "inline") {
		t.Fatalf("png: %s %q", w.Body, w.Header().Get("Content-Disposition"))
	}
	if w := e.req("DELETE", "/api/vault/entry?path=Files/photo.png", local, testKey, ""); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
	// settings are the dashboard's only
	if w := e.req("GET", "/api/vault/settings", local, testKey, ""); !strings.Contains(w.Body.String(), `"sync":true`) {
		t.Fatalf("settings: %s", w.Body)
	}
	if w := e.req("GET", "/api/vault/settings", tsPeer, testKey, ""); w.Code != 403 {
		t.Fatalf("settings from a peer: %d", w.Code)
	}
}

func TestVaultDevicePermission(t *testing.T) {
	e := vaultEnv(t, nil)
	tok := e.pair(t, "phone1", "phone", "100.64.1.9")
	if w := e.req("GET", "/api/vault/tree", "100.64.1.9:5000", tok, ""); w.Code != 200 {
		t.Fatalf("phone with files: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/vault", "100.64.1.9:5000", tok, ""); strings.Contains(w.Body.String(), `"root"`) {
		t.Fatalf("the folder path is the dashboard's: %s", w.Body)
	}
	e.setPerm("phone1", auth.PermFiles, auth.Ask)
	if w := e.req("GET", "/api/vault/tree", "100.64.1.9:5000", tok, ""); w.Code != 403 {
		t.Fatalf("ask isn't prompted: %d", w.Code)
	}
	e.setPerm("phone1", auth.PermFiles, auth.Allow)
	if w := e.req("GET", "/api/vault/sync/manifest", "100.64.1.9:5000", tok, ""); w.Code != 403 {
		t.Fatalf("phones don't sync: %d", w.Code)
	}
	if w := e.req("GET", "/api/vault/sync/manifest", tsPeer, testKey, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"vault":"`) {
		t.Fatalf("PC manifest: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/vault/tree", "100.64.1.9:5000", "wrong", ""); w.Code != 401 {
		t.Fatalf("no token: %d", w.Code)
	}
}

func TestVaultAgentRoutes(t *testing.T) {
	e := vaultEnv(t, nil)
	if w := e.xreq("GET", "/api/x/v1/vault/search?q=welcome", "", ""); w.Code != 401 {
		t.Fatalf("without a token: %d", w.Code)
	}
	tok := connectAgent(t, e)
	if w := e.xreq("GET", "/api/x/v1/vault/search?q=welcome", tok, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "Welcome.md") {
		t.Fatalf("read: %d %s", w.Code, w.Body)
	}
	if w := e.xreq("POST", "/api/x/v1/vault/append?path=Inbox/Log.md", tok, `{"text":"hi"}`); w.Code != 200 || !strings.Contains(w.Body.String(), "hi") {
		t.Fatalf("write: %d %s", w.Code, w.Body)
	}
	if w := e.xreq("PUT", "/api/x/v1/vault/settings", tok, `{"sync":false}`); w.Code == 200 {
		t.Fatal("agents can't change settings")
	}
}

// handlerTransport delivers requests to another PC's handler, as if from tailnet address from.
type handlerTransport struct {
	peer *env
	from string
}

func (h handlerTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.URL.Scheme, r2.URL.Host, r2.Host = "http", "127.0.0.1:47800", "127.0.0.1:47800"
	r2.RequestURI = r2.URL.RequestURI()
	r2.RemoteAddr = h.from
	w := httptest.NewRecorder()
	h.peer.srv.Handler().ServeHTTP(w, r2)
	return w.Result(), nil
}

func TestVaultSyncBetweenPCs(t *testing.T) {
	const ipA, ipB = "100.64.1.7", "100.64.1.8"
	b := vaultEnv(t, nil)
	var a *env
	a = vaultEnv(t, func(o *Options) { o.Client = &http.Client{Transport: handlerTransport{peer: b, from: ipA + ":5000"}} })
	tokAtB := b.pair(t, "pcA", "pc", ipA) // what A presents to B
	a.pairAgent(t, "pcB", ipB, 47800, tokAtB)
	devB := model.Device{ID: "pcB", Name: "Laptop", Host: ipB, Port: 47800, Agent: true, Online: true}
	va, _ := a.srv.vaultOpen()
	vb, _ := b.srv.vaultOpen()
	vb.Write("From B.md", "hello from b", "")
	vb.Write("Welcome.md", "b's welcome", "")
	if !a.srv.vaultPull(context.Background(), va, devB) {
		t.Fatalf("nothing pulled: %+v", a.srv.vaultSyncStatus())
	}
	if n, err := va.Read("From B.md"); err != nil || n.Content != "hello from b" {
		t.Fatalf("pulled: %+v %v", n, err)
	}
	// both PCs seeded their own Welcome.md: a conflict, newest wins, the loser is kept
	found := false
	for _, en := range va.List() {
		if strings.Contains(en.Path, "(conflict") {
			found = true
		}
	}
	if n, _ := va.Read("Welcome.md"); n.Content != "b's welcome" || !found {
		t.Fatalf("welcome %q conflict copy %v", n.Content, found)
	}
	st := a.srv.vaultSyncStatus()["peers"].([]vaultPeer)
	if len(st) != 1 || st[0].LastErr != "" || st[0].LastSync.IsZero() {
		t.Fatalf("status %+v", st)
	}
	// unchanged: 304, nothing to do
	if a.srv.vaultPull(context.Background(), va, devB) {
		t.Fatal("pulled again")
	}
	// a deletion on B reaches A
	vb.Delete("From B.md")
	a.srv.vaultPull(context.Background(), va, devB)
	if _, err := va.Read("From B.md"); err == nil {
		t.Fatal("not deleted")
	}
	// sync off on B: refused, explained
	b.cfg.Update(func(c *config.Config) error { c.Vault.SyncOff = true; return nil })
	vb.Write("x.md", "x", "")
	a.srv.vaultPull(context.Background(), va, devB)
	if st := a.srv.vaultSyncStatus()["peers"].([]vaultPeer); !strings.Contains(st[0].LastErr, "off") {
		t.Fatalf("sync off: %+v", st)
	}
}

// Notes sync only with PCs whose "files" permission on this PC is allow: a PC set to deny or ask can't have its
// manifest applied to this vault.
func TestVaultSyncNeedsLocalFilesPermission(t *testing.T) {
	e, _ := sceneEnv(t, nil) // lap1: a paired PC that is online
	if got := e.srv.vaultPeers(); len(got) != 1 || got[0].ID != "lap1" {
		t.Fatalf("peers with files allowed: %+v", got)
	}
	for _, d := range []auth.Decision{auth.Deny, auth.Ask} {
		e.setPerm("lap1", auth.PermFiles, d)
		if got := e.srv.vaultPeers(); len(got) != 0 {
			t.Errorf("files=%s: still syncing with %+v", d, got)
		}
	}
}

func TestVaultBulkImport(t *testing.T) {
	e := vaultEnv(t, nil)
	send := func(target, name string, body []byte) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "http://127.0.0.1:47800"+target, bytes.NewReader(body))
		r.RemoteAddr = local
		r.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.session()})
		if name != "" {
			r.Header.Set(nameHeader, url.PathEscape(name))
		}
		w := httptest.NewRecorder()
		e.srv.Handler().ServeHTTP(w, r)
		return w
	}
	if w := send("/api/vault/upload?folder=Trips", "Japan/day 1.md", []byte("# Day 1")); w.Code != 200 || !strings.Contains(w.Body.String(), `"Trips/Japan/day 1.md"`) {
		t.Fatalf("relative upload: %d %s", w.Code, w.Body)
	}
	if w := send("/api/vault/upload", "../../etc/passwd", []byte("x")); w.Code != 400 {
		t.Fatalf("escape: %d %s", w.Code, w.Body)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	f, _ := zw.Create("Vault/Ideas.md")
	f.Write([]byte("ideas"))
	big, _ := zw.CreateHeader(&zip.FileHeader{Name: "Vault/big.bin", Method: zip.Store})
	big.Write(bytes.Repeat([]byte("x"), 200<<10)) // over the 64 KB API limit: imports lift it
	zw.Close()
	w := send("/api/vault/import?folder=Old", "", buf.Bytes())
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"imported":2`) {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	if w := e.req("GET", "/api/vault/note?path=Old/Ideas.md", local, testKey, ""); w.Code != 200 {
		t.Fatalf("imported note: %d", w.Code)
	}
	// the agents' mount has the same body limits
	tok := connectAgent(t, e)
	if w := e.xreq("PUT", "/api/x/v1/vault/file?path=Files/big.bin", tok, strings.Repeat("y", 300<<10)); w.Code != 200 {
		t.Fatalf("agent upload over 64 KB: %d %s", w.Code, w.Body)
	}
}

func TestVaultRelocateToDrive(t *testing.T) {
	e := vaultEnv(t, nil)
	drive := t.TempDir() // "My Drive"
	old := googleDrives
	googleDrives = func() []string { return []string{drive} }
	t.Cleanup(func() { googleDrives = old })
	if w := e.req("GET", "/api/vault/settings", local, testKey, ""); !strings.Contains(w.Body.String(), `"inDrive":false`) {
		t.Fatalf("settings: %s", w.Body)
	}
	v, _ := e.srv.vaultOpen()
	v.Write("Mine.md", "my note", "")
	// the laptop put its vault there already: same Welcome text (identical), one different note
	other, _ := vault.Open(filepath.Join(drive, driveVaultName))
	other.Write("Mine.md", "laptop's version", "")
	w := e.req("POST", "/api/vault/relocate", local, testKey, `{"drive":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"conflicts":1`) {
		t.Fatalf("relocate: %d %s", w.Code, w.Body)
	}
	v2, _ := e.srv.vaultOpen()
	if v2.Root() != filepath.Join(drive, driveVaultName) || v2.ID() != other.ID() {
		t.Fatalf("now at %s", v2.Root())
	}
	if n, _ := v2.Read("Mine.md"); n.Content != "laptop's version" {
		t.Fatalf("overwrote: %q", n.Content)
	}
	if hits := v2.Search(`"my note"`, vault.SearchOpts{}); len(hits) != 1 || !strings.Contains(hits[0].Path, "(conflict") {
		t.Fatalf("this PC's copy: %+v", hits)
	}
	if w := e.req("GET", "/api/vault/settings", local, testKey, ""); !strings.Contains(w.Body.String(), `"inDrive":true`) {
		t.Fatalf("settings after: %s", w.Body)
	}
	if _, err := os.Stat(filepath.Join(v.Root(), "Mine.md")); err != nil {
		t.Fatal("the old folder was touched")
	}
}
