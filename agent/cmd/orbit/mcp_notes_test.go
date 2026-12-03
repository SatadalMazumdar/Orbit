// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// serveVault is a tiny /api/x/v1/vault for the fake Orbit; f.mu is held.
func (f *fakeOrbit) serveVault(w http.ResponseWriter, r *http.Request, tok string, write func(int, any)) {
	p := r.URL.Query().Get("path")
	switch strings.TrimPrefix(r.URL.Path, "/api/x/v1/vault") {
	case "/search":
		var hits []map[string]any
		for k, v := range f.vault {
			if strings.Contains(string(v), r.URL.Query().Get("q")) {
				hits = append(hits, map[string]any{"path": k, "kind": "note", "title": strings.TrimSuffix(k, ".md"), "snippet": string(v), "mtime": 0})
			}
		}
		write(200, map[string]any{"hits": hits})
	case "/note":
		if r.Method == "PUT" {
			var in struct{ Content, IfHash string }
			json.NewDecoder(r.Body).Decode(&in)
			if _, ok := f.vault[p]; ok && in.IfHash == "new" {
				write(409, map[string]string{"error": "that name is taken"})
				return
			}
			f.vault[p] = []byte(in.Content)
			write(200, map[string]any{"path": p, "title": "T"})
			return
		}
		c, ok := f.vault[p]
		if !ok {
			write(404, map[string]string{"error": "not found"})
			return
		}
		write(200, map[string]any{"path": p, "title": "T", "content": string(c), "tags": []string{"x"}, "mtime": 0,
			"links": []map[string]string{{"target": "Other", "path": ""}}, "backlinks": []map[string]string{{"path": "Home.md"}}})
	case "/append":
		var in struct{ Text string }
		json.NewDecoder(r.Body).Decode(&in)
		f.vault[p] = append(f.vault[p], []byte(in.Text+"\n")...)
		write(200, map[string]any{"path": p, "title": "T"})
	case "/upload":
		b, _ := io.ReadAll(r.Body)
		n, _ := url.PathUnescape(r.Header.Get("X-Orbit-Name"))
		name := cmpOr(r.URL.Query().Get("folder"), "Files") + "/" + n
		f.vault[name] = b
		write(200, map[string]any{"path": name, "size": len(b)})
	case "/file":
		if r.Method == "PUT" {
			b, _ := io.ReadAll(r.Body)
			f.vault[p] = b
			write(200, map[string]any{"path": p, "size": len(b)})
			return
		}
		w.WriteHeader(200)
		w.Write(f.vault[p])
	default:
		write(404, map[string]string{"error": "not found"})
	}
}

func TestMCPNotes(t *testing.T) {
	f, o := newFakeOrbit(t)
	f.tokens["orbx_ok"] = true
	f.vault["Inbox/Idea.md"] = []byte("rocket idea")
	saveToken(t, o, "orbx_ok")
	got := session(t, o, initLine,
		callLine(1, "notes_search", `{"query":"rocket"}`),
		callLine(2, "notes_read", `{"path":"Inbox/Idea"}`),
		callLine(3, "notes_write", `{"path":"Inbox/Idea.md","content":"x"}`),
		callLine(4, "notes_write", `{"path":"Log","content":"- one","mode":"append"}`),
		callLine(5, "notes_write", `{"path":"pic.png","content":"x"}`),
	)
	if text, isErr := toolText(t, got["1"]); isErr || !strings.Contains(text, "Inbox/Idea.md") || !strings.Contains(text, "rocket idea") {
		t.Errorf("search: %q", text)
	}
	if text, isErr := toolText(t, got["2"]); isErr || !strings.Contains(text, "----- content -----\nrocket idea") || !strings.Contains(text, "Other (no such note yet)") ||
		!strings.Contains(text, "linked from: Home.md") {
		t.Errorf("read: %q", text)
	}
	if text, isErr := toolText(t, got["3"]); !isErr || !strings.Contains(text, "already exists") {
		t.Errorf("create over existing: %q", text)
	}
	if _, isErr := toolText(t, got["4"]); isErr || string(f.vault["Log.md"]) != "- one\n" {
		t.Errorf("append: %q", f.vault["Log.md"])
	}
	if _, isErr := toolText(t, got["5"]); !isErr {
		t.Error("a .png note was written")
	}
}

func TestMCPFiles(t *testing.T) {
	f, o := newFakeOrbit(t)
	f.tokens["orbx_ok"] = true
	saveToken(t, o, "orbx_ok")
	dir := t.TempDir()
	src := filepath.Join(dir, "report.pdf")
	os.WriteFile(src, []byte("%PDF-1"), 0o600)
	out := filepath.Join(dir, "out")
	os.Mkdir(out, 0o700)
	b, _ := json.Marshal(map[string]any{"local_path": src})
	got := session(t, o, initLine, callLine(1, "files_put", string(b)))
	if text, isErr := toolText(t, got["1"]); isErr || string(f.vault["Files/report.pdf"]) != "%PDF-1" {
		t.Fatalf("put: %q %q", text, f.vault)
	}
	b, _ = json.Marshal(map[string]any{"path": "Files/report.pdf", "local_path": out})
	b2, _ := json.Marshal(map[string]any{"path": "Files/report.pdf", "local_path": "relative/x"})
	got = session(t, o, initLine, callLine(2, "files_get", string(b)), callLine(3, "files_get", string(b2)))
	if text, isErr := toolText(t, got["2"]); isErr {
		t.Fatalf("get: %q", text)
	}
	if c, _ := os.ReadFile(filepath.Join(out, "report.pdf")); string(c) != "%PDF-1" {
		t.Fatalf("got %q", c)
	}
	if _, isErr := toolText(t, got["3"]); !isErr {
		t.Error("relative local_path accepted")
	}
	got = session(t, o, initLine, callLine(4, "files_get", string(b)))
	if text, _ := toolText(t, got["4"]); !strings.Contains(text, "exists") {
		t.Errorf("overwrote without asking: %q", text)
	}
}

func TestMCPFilesGetDestinations(t *testing.T) {
	home, _ := os.UserHomeDir()
	for _, p := range []string{filepath.Join(home, ".ssh", "authorized_keys"), filepath.Join(home, ".bashrc"), "/etc/x", home + "/x"} {
		if getAllowed(p) {
			t.Errorf("allowed %s", p)
		}
	}
	for _, p := range []string{filepath.Join(home, "Downloads", "a.pdf"), filepath.Join(os.TempDir(), "a.txt")} {
		if !getAllowed(p) {
			t.Errorf("refused %s", p)
		}
	}
	if !hiddenPath("/home/u/.gnupg/key") || hiddenPath("/home/u/Docs/a.txt") {
		t.Error("hiddenPath")
	}
}

// files_put and notes_import check the real path: a link with a harmless name into a hidden folder or into Orbit's
// own folder is refused like its target, and an imported folder never takes Orbit's folder along.
// Application data folders hold other apps' secrets without a "." in the name (browser profiles, tokens): refused,
// while the temporary folder (inside AppData on Windows) stays usable for what the agent made.
func TestMCPFilesPutRefusesAppData(t *testing.T) {
	f, o := newFakeOrbit(t)
	f.tokens["orbx_ok"] = true
	saveToken(t, o, "orbx_ok")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cfg, tmp := filepath.Join(dir, "AppConfig"), filepath.Join(dir, "AppConfig", "Temp")
	os.MkdirAll(filepath.Join(cfg, "Browser"), 0o700)
	os.MkdirAll(tmp, 0o700)
	os.WriteFile(filepath.Join(cfg, "Browser", "Login Data"), []byte("PASSWORDS"), 0o600)
	os.WriteFile(filepath.Join(tmp, "report.txt"), []byte("made by the agent"), 0o600)
	t.Setenv("XDG_CONFIG_HOME", cfg) // os.UserConfigDir on Linux
	t.Setenv("AppData", cfg)         // … on Windows
	t.Setenv("TMPDIR", tmp)          // os.TempDir
	t.Setenv("TMP", tmp)
	if runtime.GOOS == "darwin" {
		t.Skip("the Mac's application folder is ~/Library, not set by a variable")
	}
	put := func(id int, p string) (string, bool) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"local_path": p})
		return toolText(t, session(t, o, initLine, callLine(id, "files_put", string(b)))[strconv.Itoa(id)])
	}
	if text, isErr := put(1, filepath.Join(cfg, "Browser", "Login Data")); !isErr || !strings.Contains(text, "aren't shared") {
		t.Fatalf("a browser profile was shared: %q (error %v)", text, isErr)
	}
	if len(f.vault) != 0 {
		t.Fatalf("something reached the vault: %v", f.vault)
	}
	if text, isErr := put(2, filepath.Join(tmp, "report.txt")); isErr || string(f.vault["Files/report.txt"]) != "made by the agent" {
		t.Fatalf("a file in the temporary folder: %q %v", text, f.vault)
	}
}

func TestMCPFilesPutResolvesLinks(t *testing.T) {
	f, o := newFakeOrbit(t)
	f.tokens["orbx_ok"] = true
	saveToken(t, o, "orbx_ok")
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, ".keys"), 0o700)
	os.WriteFile(filepath.Join(dir, ".keys", "key.pem"), []byte("PRIVATE"), 0o600)
	os.WriteFile(filepath.Join(dir, "plain.txt"), []byte("fine"), 0o600)
	link := func(target, name string) string {
		t.Helper()
		l := filepath.Join(dir, name)
		if err := os.Symlink(target, l); err != nil {
			t.Skipf("no symlinks here: %v", err)
		}
		return l
	}
	put := func(id int, p string) (string, bool) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"local_path": p})
		return toolText(t, session(t, o, initLine, callLine(id, "files_put", string(b)))[strconv.Itoa(id)])
	}
	for i, p := range []string{
		link(filepath.Join(dir, ".keys", "key.pem"), "notes.txt"),           // a file link into a hidden folder
		filepath.Join(link(filepath.Join(dir, ".keys"), "docs"), "key.pem"), // a folder link into it
		link(filepath.Join(o.dir, "mcp.json"), "settings.json"),             // Orbit's own token file
		filepath.Join(o.dir, "mcp.json"),                                    // and directly
	} {
		if text, isErr := put(i+1, p); !isErr || !strings.Contains(text, "aren't shared") {
			t.Errorf("files_put %s: %q (error %v)", p, text, isErr)
		}
	}
	if len(f.vault) != 0 {
		t.Fatalf("something reached the vault: %v", f.vault)
	}
	// a link to an ordinary file still works
	if text, isErr := put(9, link(filepath.Join(dir, "plain.txt"), "alias.txt")); isErr || string(f.vault["Files/alias.txt"]) != "fine" {
		t.Fatalf("link to a plain file: %q %v", text, f.vault)
	}

	// notes_import: a link to a hidden folder is refused; Orbit's folder inside an imported folder is skipped
	b, _ := json.Marshal(map[string]any{"local_path": filepath.Join(dir, "docs")})
	if text, isErr := toolText(t, session(t, o, initLine, callLine(20, "notes_import", string(b)))["20"]); !isErr {
		t.Errorf("notes_import through a link into a hidden folder: %q", text)
	}
	home := filepath.Join(dir, "home")
	os.MkdirAll(filepath.Join(home, "Notes"), 0o700)
	os.WriteFile(filepath.Join(home, "Notes", "a.md"), []byte("a"), 0o600)
	o.data = filepath.Join(home, "OrbitData")
	os.MkdirAll(o.data, 0o700)
	os.WriteFile(filepath.Join(o.data, "config.json"), []byte("{}"), 0o600)
	b, _ = json.Marshal(map[string]any{"local_path": home})
	if text, isErr := toolText(t, session(t, o, initLine, callLine(21, "notes_import", string(b)))["21"]); isErr || !strings.Contains(text, "Imported 1 of 1") {
		t.Fatalf("import of a folder that holds Orbit's: %q", text)
	}
	if _, took := f.vault["Imported/home/OrbitData/config.json"]; took || string(f.vault["Imported/home/Notes/a.md"]) != "a" {
		t.Fatalf("vault %v", f.vault)
	}
}

func TestMCPNotesImportFolder(t *testing.T) {
	f, o := newFakeOrbit(t)
	f.tokens["orbx_ok"] = true
	saveToken(t, o, "orbx_ok")
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "Vault", "Sub"), 0o700)
	os.MkdirAll(filepath.Join(dir, "Vault", ".obsidian"), 0o700)
	os.WriteFile(filepath.Join(dir, "Vault", "a.md"), []byte("a"), 0o600)
	os.WriteFile(filepath.Join(dir, "Vault", "Sub", "b.md"), []byte("b"), 0o600)
	os.WriteFile(filepath.Join(dir, "Vault", ".obsidian", "app.json"), []byte("{}"), 0o600)
	b, _ := json.Marshal(map[string]any{"local_path": filepath.Join(dir, "Vault")})
	got := session(t, o, initLine, callLine(1, "notes_import", string(b)))
	if text, isErr := toolText(t, got["1"]); isErr || !strings.Contains(text, "Imported 2 of 2") {
		t.Fatalf("import: %q", text)
	}
	if string(f.vault["Imported/Vault/Sub/b.md"]) != "b" || len(f.vault) != 2 {
		t.Fatalf("vault %v", f.vault)
	}
}
