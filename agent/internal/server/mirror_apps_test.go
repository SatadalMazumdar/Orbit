// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"orbit/internal/adb"
)

// fakeInjectorAsk answers the injector's questions in the fake adb (TestHelperFakeADB).
func fakeInjectorAsk(f fakeADB, line string) {
	verb, rest, _ := strings.Cut(line, " ")
	if _, err := os.Stat(f.path("oldinj")); err == nil {
		fmt.Println("error unknown command: " + verb)
		return
	}
	switch verb {
	case "apps":
		fmt.Println(`app org.zed.app "Zed \"q\""`)
		fmt.Println("noise from the platform")
		fmt.Println(`app com.android.chrome "Chrome"`)
		fmt.Println(`app bad;pkg "Evil"`)
		fmt.Println(`app com.example.nolabel ""`)
		fmt.Println(`app com.android.chrome "Chrome"`)
		fmt.Println(`app com.android.calc "calculator"`)
		fmt.Println("apps end")
	case "launch":
		if rest == "com.android.chrome" {
			fmt.Println("launched " + rest)
		} else {
			fmt.Println("launch-failed " + rest + ` "no launcher activity"`)
		}
	case "icon":
		if rest == "com.android.chrome" {
			fmt.Println("icon " + rest + " " + base64.StdEncoding.EncodeToString([]byte("\x89PNG\r\n\x1a\nfake")))
		} else {
			fmt.Println("icon " + rest + " -")
		}
	case "exists":
		var p string
		json.Unmarshal([]byte(rest), &p)
		ans := "no"
		if _, err := os.Stat(filepath.Join(f.path("phone"), strings.TrimPrefix(p, adb.DownloadDir))); err == nil {
			ans = "yes"
		}
		fmt.Println("exists " + ans + " " + rest)
	case "scan":
		fmt.Println("scanned " + rest)
	}
}

func TestPushNames(t *testing.T) {
	for in, want := range map[string]string{
		"photo.jpg": "photo.jpg", `C:\Users\me\Pictures\cat.png`: "cat.png", "../../etc/passwd": "passwd", "a\nb\x00c.txt": "abc.txt",
		".bashrc": "bashrc", "-rf": "_-rf", "": "file", "...": "file", "what?.pdf": "what.pdf", "Résumé.pdf": "Résumé.pdf",
		"x\u202egnp.exe": "xgnp.exe", "dir/": "dir",
	} {
		if got := pushName(in); got != want || !adb.ValidName(got) {
			t.Errorf("pushName(%q) = %q, want %q", in, got, want)
		}
	}
	if n := pushName(strings.Repeat("é", 300) + ".jpg"); !adb.ValidName(n) || len(n) > adb.MaxNameBytes-10 {
		t.Errorf("long name %q (%d)", n, len(n))
	}
	for _, c := range []struct {
		name string
		n    int
		want string
	}{
		{"photo.jpg", 1, "photo.jpg"}, {"photo.jpg", 2, "photo (2).jpg"}, {"notes", 3, "notes (3)"}, {"a.tar.gz", 2, "a (2).tar.gz"},
		{"v1.2.zip", 12, "v1.2 (12).zip"}, {"x.verylongextensionthatisnotone", 2, "x.verylongextensionthatisnotone (2)"},
	} {
		if got := numberedName(c.name, c.n); got != c.want {
			t.Errorf("numberedName(%q, %d) = %q", c.name, c.n, got)
		}
	}
	long := strings.Repeat("ü", 95) + ".jpeg" // 195 bytes
	if got := numberedName(long, 999); len(got) > adb.MaxNameBytes || !strings.HasSuffix(got, " (999).jpeg") || !adb.ValidName(got) {
		t.Errorf("long numbered %q (%d)", got, len(got))
	}
}

func TestInjectorReplies(t *testing.T) {
	for _, l := range []string{"app a.b \"x\"", "apps end", "launched a.b", "launch-failed a.b \"x\"", "icon a.b -", "exists no \"/x\"", "scanned \"/x\"", "error unknown command: apps"} {
		if !isInjectorReply(l) {
			t.Errorf("%q isn't a reply", l)
		}
	}
	for _, l := range []string{"ready", "size 1 2 0", "error power unsupported", "pong", "applause", ""} {
		if isInjectorReply(l) {
			t.Errorf("%q is a reply", l)
		}
	}
	for l, want := range map[string]phoneApp{
		`app com.x.y "Mail"`: {"com.x.y", "Mail"}, `app com.x.y ""`: {"com.x.y", "com.x.y"}, `app com.x.y nojson`: {"com.x.y", "com.x.y"},
		`app com.x.y "a\u0007b\n"`: {"com.x.y", "ab"},
	} {
		if got, ok := parseAppLine(l); !ok || got != want {
			t.Errorf("%q: %+v %v", l, got, ok)
		}
	}
	for _, l := range []string{`app bad "x"`, `app com.x;y "x"`, `apps end`, `app`} {
		if a, ok := parseAppLine(l); ok {
			t.Errorf("%q parsed: %+v", l, a)
		}
	}
	got := sortApps([]phoneApp{{"b.b", "beta"}, {"a.a", "Alpha"}, {"c.c", "alpha"}, {"a.a", "Alpha"}})
	if !slices.Equal(got, []phoneApp{{"a.a", "Alpha"}, {"c.c", "alpha"}, {"b.b", "beta"}}) {
		t.Errorf("sorted %+v", got)
	}
}

func pushReq(e *env, name, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "http://127.0.0.1:47800/api/devices/android-1/mirror/push", strings.NewReader(body))
	r.RemoteAddr = local
	r.AddCookie(&http.Cookie{Name: sessionCookie, Value: e.session()})
	r.Header.Set(nameHeader, url.QueryEscape(name))
	w := httptest.NewRecorder()
	e.srv.Handler().ServeHTTP(w, r)
	return w
}

func TestMirrorAppsAndPush(t *testing.T) {
	shortMirrorTimes(t)
	e := newEnv(t, nil)
	e.phone(t, "android-1")
	f := useFakeADB(t)
	pushDir := t.TempDir()
	oldDir := mirrorPushDir
	mirrorPushDir = func() string { return pushDir }
	t.Cleanup(func() { mirrorPushDir = oldDir })
	connectFake(t, e)
	if w := e.req("GET", "/api/devices/android-1/mirror/apps", local, testKey, ""); w.Code != 409 {
		t.Errorf("apps without a mirror: %d", w.Code)
	}
	if w := pushReq(e, "a.txt", "x"); w.Code != 409 {
		t.Errorf("push without a mirror: %d", w.Code)
	}
	if w := e.req("GET", "/api/devices/android-1/mirror/apps", tsPeer, testKey, ""); w.Code != 403 {
		t.Errorf("remote: %d", w.Code)
	}
	code, recs, stop := openMirror(t, e, "")
	defer stop()
	if code != 200 {
		t.Fatalf("stream: %d", code)
	}
	go func() { // keep the stream flowing
		for range recs {
		}
	}()
	// wait for the injector to take input
	for deadline := time.Now().Add(10 * time.Second); ; {
		m := e.srv.mirrorOf("android-1")
		if m != nil {
			m.inMu.Lock()
			ready := m.in != nil
			m.inMu.Unlock()
			if ready {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("input never ready")
		}
		time.Sleep(20 * time.Millisecond)
	}

	// apps: sorted by name, odd packages dropped, each once, no label = the package
	w := e.req("GET", "/api/devices/android-1/mirror/apps", local, testKey, "")
	var apps struct{ Apps []phoneApp }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &apps) != nil {
		t.Fatalf("apps: %d %s", w.Code, w.Body)
	}
	want := []phoneApp{{"com.android.calc", "calculator"}, {"com.android.chrome", "Chrome"}, {"com.example.nolabel", "com.example.nolabel"}, {"org.zed.app", `Zed "q"`}}
	if !slices.Equal(apps.Apps, want) {
		t.Errorf("apps %+v", apps.Apps)
	}
	// launch
	if w := e.req("POST", "/api/devices/android-1/mirror/launch", local, testKey, `{"pkg":"com.android.chrome"}`); w.Code != 200 {
		t.Errorf("launch: %d %s", w.Code, w.Body)
	}
	if w := e.req("POST", "/api/devices/android-1/mirror/launch", local, testKey, `{"pkg":"com.missing.app"}`); w.Code != 502 || !strings.Contains(w.Body.String(), "no launcher activity") {
		t.Errorf("launch missing: %d %s", w.Code, w.Body)
	}
	for _, bad := range []string{`{"pkg":"com.x;reboot"}`, `{"pkg":"chrome"}`, `{"pkg":"com.x\nkey power"}`, `{}`} {
		if w := e.req("POST", "/api/devices/android-1/mirror/launch", local, testKey, bad); w.Code != 400 {
			t.Errorf("launch %s: %d", bad, w.Code)
		}
	}
	// icons: PNG or 404, asked once
	for range 2 {
		w := e.req("GET", "/api/devices/android-1/mirror/icon?pkg=com.android.chrome", local, testKey, "")
		if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "\x89PNG\r\n\x1a\nfake" {
			t.Errorf("icon: %d %q", w.Code, w.Body)
		}
	}
	if w := e.req("GET", "/api/devices/android-1/mirror/icon?pkg=org.zed.app", local, testKey, ""); w.Code != 404 {
		t.Errorf("no icon: %d", w.Code)
	}
	if w := e.req("GET", "/api/devices/android-1/mirror/icon?pkg=../x", local, testKey, ""); w.Code != 400 {
		t.Errorf("bad icon pkg: %d", w.Code)
	}

	// push: a free name next to the one that's there, the temp file gone, the media scanner asked
	os.MkdirAll(f.path("phone"), 0o700)
	os.WriteFile(filepath.Join(f.path("phone"), "photo.jpg"), []byte("old"), 0o600)
	w = pushReq(e, `C:\pics\photo.jpg`, "new picture")
	var res struct {
		OK         bool
		Name, Path string
		Size       int64
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Name != "photo (2).jpg" || res.Path != "/sdcard/Download/photo (2).jpg" || res.Size != 11 {
		t.Fatalf("push: %d %s", w.Code, w.Body)
	}
	if b, _ := os.ReadFile(filepath.Join(f.path("phone"), "photo (2).jpg")); string(b) != "new picture" {
		t.Errorf("on the phone: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(f.path("phone"), "photo.jpg")); string(b) != "old" {
		t.Error("overwritten")
	}
	if left, _ := os.ReadDir(pushDir); len(left) != 0 {
		t.Errorf("temp files left: %v", left)
	}
	w = pushReq(e, "../../evil\nname.txt", "x")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Name != "evilname.txt" {
		t.Errorf("sanitised push: %d %s", w.Code, w.Body)
	}
	if !slices.ContainsFunc(f.calls(), func(l string) bool {
		return strings.HasPrefix(l, "-s 100.64.9.1:41237 push "+pushDir+string(filepath.Separator)+"push-") && strings.HasSuffix(l, ".part /sdcard/Download/photo (2).jpg")
	}) {
		t.Errorf("push args: %q", f.calls())
	}
	if in := f.read("input"); !strings.Contains(in, "exists \"/sdcard/Download/photo.jpg\"\nexists \"/sdcard/Download/photo (2).jpg\"\nscan \"/sdcard/Download/photo (2).jpg\"\n") {
		t.Errorf("injector got %q", in)
	}
	f.touch("nospace")
	if w := pushReq(e, "big.bin", "x"); w.Code != 502 || !strings.Contains(w.Body.String(), "No space left on device") {
		t.Errorf("no space: %d %s", w.Code, w.Body)
	}
	os.Remove(f.path("nospace"))
	// an older Orbit app on the phone: a clear message, not a timeout
	f.touch("oldinj")
	if w := e.req("GET", "/api/devices/android-1/mirror/apps", local, testKey, ""); w.Code != 502 || !strings.Contains(w.Body.String(), "too old") {
		t.Errorf("old injector: %d %s", w.Code, w.Body)
	}
	if strings.Count(f.read("input"), "icon com.android.chrome\n") != 1 {
		t.Errorf("icon asked again: %q", f.read("input"))
	}
	stop()
	if w := e.req("POST", "/api/devices/android-1/mirror/launch", local, testKey, `{"pkg":"com.android.chrome"}`); w.Code != 409 {
		t.Errorf("launch after the end: %d", w.Code)
	}
}

func TestPhoneAppShortcutID(t *testing.T) {
	for id, want := range map[string]bool{
		"phoneapp:bab21d64fc454acf:Y29tLmFuZHJvaWQuY2hyb21l": true, "phoneapp:acc%3Ax:Y29tLmFuZHJvaWQuY2hyb21l": true,
		"phoneapp:bab21d64fc454acf": false, "phoneapp::Y29t": false, "phoneapp:dev:a+b/": false, "phoneapp:dev:has space": false,
	} {
		if got := validShortcutID(id); got != want {
			t.Errorf("validShortcutID(%q) = %v, want %v", id, got, want)
		}
	}
}
