// SPDX-License-Identifier: GPL-3.0-or-later

package adb

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestCandidatesAndFind(t *testing.T) {
	j := filepath.Join
	env := map[string]string{"LOCALAPPDATA": j("/L"), "ProgramFiles": j("/PF"), "ProgramFiles(x86)": j("/PF86")}
	f := Finder{GOOS: "windows", Getenv: func(k string) string { return env[k] }, Home: "/home/u",
		LookPath: func(name string) (string, error) {
			if name != "adb.exe" {
				t.Errorf("looked up %q", name)
			}
			return j("/path", "adb.exe"), nil
		}}
	want := []string{j("/cfg", "adb.exe"), j("/path", "adb.exe"), j("/L", "Android", "Sdk", "platform-tools", "adb.exe"),
		j("/PF", "platform-tools", "adb.exe"), j("/PF", "Android", "platform-tools", "adb.exe"), j("/PF", "Android", "android-sdk", "platform-tools", "adb.exe"),
		j("/PF86", "platform-tools", "adb.exe"), j("/PF86", "Android", "platform-tools", "adb.exe"), j("/PF86", "Android", "android-sdk", "platform-tools", "adb.exe")}
	if got := f.Candidates(j("/cfg", "adb.exe")); !slices.Equal(got, want) {
		t.Errorf("windows order:\n%q\nwant\n%q", got, want)
	}
	have := map[string]bool{}
	f.IsFile = func(p string) bool { return have[p] }
	if got := f.Find(j("/cfg", "adb.exe")); got != "" {
		t.Errorf("nothing there: %q", got)
	}
	have[want[2]] = true
	if got := f.Find(""); got != want[2] {
		t.Errorf("SDK: %q", got)
	}
	have[want[1]] = true
	if got := f.Find(""); got != want[1] {
		t.Errorf("PATH before the SDK: %q", got)
	}
	have[want[0]] = true
	if got := f.Find(want[0]); got != want[0] {
		t.Errorf("config first: %q", got)
	}
	// PATH that isn't absolute (Go refuses ".") is skipped; no LOCALAPPDATA → the profile's
	f.LookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	delete(env, "LOCALAPPDATA")
	if got := f.Candidates(""); got[0] != j("/home/u", "AppData", "Local", "Android", "Sdk", "platform-tools", "adb.exe") {
		t.Errorf("no LOCALAPPDATA: %q", got)
	}

	mac := Finder{GOOS: "darwin", Home: "/Users/u", LookPath: func(string) (string, error) { return "", exec.ErrNotFound }}
	if got := mac.Candidates(""); !slices.Equal(got, []string{j("/Users/u", "Library", "Android", "sdk", "platform-tools", "adb"), "/opt/homebrew/bin/adb", "/usr/local/bin/adb"}) {
		t.Errorf("mac: %q", got)
	}
	lin := Finder{GOOS: "linux", Home: "/home/u"}
	if got := lin.Candidates(""); !slices.Equal(got, []string{j("/home/u", "Android", "Sdk", "platform-tools", "adb")}) {
		t.Errorf("linux: %q", got)
	}
}

func TestCheckPath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "adb")
	os.WriteFile(exe, []byte("x"), 0o755)
	os.WriteFile(filepath.Join(dir, "evil"), []byte("x"), 0o755)
	f := Finder{GOOS: "linux", IsFile: isFile}
	for in, want := range map[string]string{exe: exe, dir: exe, `"` + exe + `"`: exe, " " + exe + " ": exe} {
		if got, err := f.CheckPath(in); err != nil || got != want {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "adb", "relative/adb", filepath.Join(dir, "evil"), filepath.Join(dir, "nope", "adb"), exe + "\x00", dir + "\nx", "/"} {
		if got, err := f.CheckPath(in); err == nil {
			t.Errorf("%q accepted as %q", in, got)
		}
	}
	if !ValidConfigPath(`C:\x\ADB.EXE`, "windows") && filepath.IsAbs(`C:\x\ADB.EXE`) {
		t.Error("windows: any case")
	}
	if ValidConfigPath("/usr/bin/sh", "linux") || ValidConfigPath("adb", "linux") || !ValidConfigPath("/usr/bin/adb", "linux") {
		t.Error("ValidConfigPath")
	}
}

func TestValidation(t *testing.T) {
	for _, c := range []struct {
		host string
		port int
		want string
	}{
		{"100.64.100.21", 41237, "100.64.100.21:41237"}, {"192.168.1.20", 1, "192.168.1.20:1"}, {"fd7a:115c:a1e0::1", 5555, "[fd7a:115c:a1e0::1]:5555"},
		{"::ffff:10.0.0.2", 5555, "10.0.0.2:5555"},
	} {
		if got, err := Endpoint(c.host, c.port); err != nil || got != c.want {
			t.Errorf("Endpoint(%q, %d) = %q %v", c.host, c.port, got, err)
		}
		if !ValidSerial(c.want) {
			t.Errorf("ValidSerial(%q)", c.want)
		}
	}
	for _, c := range []struct {
		host string
		port int
	}{
		{"", 5555}, {"phone.local", 5555}, {"1.2.3.4;reboot", 5555}, {"1.2.3.4 && rm -rf /", 5555}, {"$(reboot)", 5555}, {"-s", 5555},
		{"1.2.3.4", 0}, {"1.2.3.4", 65536}, {"1.2.3.4", -1}, {"fe80::1%eth0", 5555}, {"0.0.0.0", 5555}, {"1.2.3.4:5", 5555},
	} {
		if got, err := Endpoint(c.host, c.port); err == nil {
			t.Errorf("Endpoint(%q, %d) accepted: %q", c.host, c.port, got)
		}
	}
	for _, s := range []string{"", "1.2.3.4", "1.2.3.4:0", "1.2.3.4:05555", " 1.2.3.4:5555", "1.2.3.4:5555;reboot", "-s:1", "emulator-5554", "[::1%lo]:5555", "1.2.3.4:5555\n"} {
		if ValidSerial(s) {
			t.Errorf("ValidSerial(%q)", s)
		}
	}
	for code, ok := range map[string]bool{"123456": true, "000000": true, "12345": false, "1234567": false, "12345a": false, " 12345": false,
		"12345\n": false, "١٢٣٤٥٦": false, "12;456": false, "": false} {
		if ValidCode(code) != ok {
			t.Errorf("ValidCode(%q) != %v", code, ok)
		}
	}
	for p, ok := range map[string]bool{"/data/app/~~Ab-_=/dev.orbit-Xy+z==/base.apk": true, "/system/app/Orbit.apk": true,
		"/data/app/x y/base.apk": false, "/data/app/$(reboot)/base.apk": false, "/data/app/a;b/base.apk": false, "data/app/base.apk": false,
		"/data/app/../../x.apk": false, "/data/app/base.apk\n": false, "/data/app/base": false, "/data/app/`id`.apk": false, "/data/app/a'b.apk": false} {
		if validAPK(p) != ok {
			t.Errorf("validAPK(%q) != %v", p, ok)
		}
	}
}

func TestArgs(t *testing.T) {
	got, err := RecordArgs("100.1.2.3:4000", RecordOpts{Kbps: 6000, W: 720, H: 1600, TimeLimit: true})
	want := []string{"-s", "100.1.2.3:4000", "exec-out", "screenrecord", "--output-format=h264", "--bit-rate", "6000000", "--size", "720x1600", "--time-limit", "0", "-"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("record: %q %v", got, err)
	}
	got, _ = RecordArgs("100.1.2.3:4000", RecordOpts{Kbps: 500})
	if !slices.Equal(got, []string{"-s", "100.1.2.3:4000", "exec-out", "screenrecord", "--output-format=h264", "--bit-rate", "500000", "-"}) {
		t.Errorf("record without size / limit: %q", got)
	}
	for _, o := range []RecordOpts{{Kbps: 0}, {Kbps: 6000, W: -2, H: 4}, {Kbps: 6000, W: 9000, H: 4}} {
		if _, err := RecordArgs("100.1.2.3:4000", o); err == nil {
			t.Errorf("%+v accepted", o)
		}
	}
	if _, err := RecordArgs("-s", RecordOpts{Kbps: 6000}); err == nil {
		t.Error("bad serial accepted")
	}
	got, err = InjectorArgs("100.1.2.3:4000", "/data/app/~~a==/dev.orbit-b==/base.apk")
	if err != nil || !slices.Equal(got, []string{"-s", "100.1.2.3:4000", "shell", "CLASSPATH=/data/app/~~a==/dev.orbit-b==/base.apk", "app_process", "/", "dev.orbit.app.mirror.Injector"}) {
		t.Errorf("injector: %q %v", got, err)
	}
	if _, err := InjectorArgs("100.1.2.3:4000", "/x.apk;reboot"); err == nil {
		t.Error("bad apk accepted")
	}
}

func TestParse(t *testing.T) {
	out := "* daemon not running; starting now at tcp:5037\n* daemon started successfully\nList of devices attached\n" +
		"100.64.100.21:41237   device product:panther model:Pixel_7 device:panther transport_id:3\n" +
		"emulator-5554          offline transport_id:1\n10.0.0.2:5555 unauthorized transport_id:4\n\n"
	got := ParseDevices(out)
	want := []Device{{"100.64.100.21:41237", "device", "Pixel 7"}, {"emulator-5554", "offline", ""}, {"10.0.0.2:5555", "unauthorized", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("devices: %+v", got)
	}
	if p := ParsePackagePath("package:/data/app/~~a==/dev.orbit-b==/split_config.arm64_v8a.apk\npackage:/data/app/~~a==/dev.orbit-b==/base.apk\n"); p != "/data/app/~~a==/dev.orbit-b==/base.apk" {
		t.Errorf("pm path: %q", p)
	}
	if p := ParsePackagePath("package:/data/app/x y/base.apk\n"); p != "" {
		t.Errorf("odd path taken: %q", p)
	}
}

// ---- a fake adb: this test binary, run as a helper process ----------------------------------------------

func TestHelperADB(t *testing.T) {
	if os.Getenv("ORBIT_FAKE_ADB") != "1" {
		t.Skip("helper")
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	if log := os.Getenv("ORBIT_FAKE_LOG"); log != "" {
		f, _ := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		fmt.Fprintln(f, strings.Join(args, " "))
		f.Close()
	}
	switch strings.Join(args, " ") {
	case "version":
		fmt.Print("Android Debug Bridge version 1.0.41\nVersion 35.0.2-12147458\nInstalled as /x/adb\n")
	case "pair 100.64.0.5:37099 123456":
		fmt.Print("Successfully paired to 100.64.0.5:37099 [guid=adb-XYZ]\n")
	case "pair 100.64.0.5:37099 654321":
		fmt.Print("Failed: Wrong password or connection was dropped.\n")
		os.Exit(1)
	case "connect 100.64.0.5:41237":
		fmt.Print("connected to 100.64.0.5:41237\n")
	case "connect 100.64.0.5:41238":
		fmt.Print("already connected to 100.64.0.5:41238\n")
	case "connect 100.64.0.5:1":
		fmt.Print("failed to connect to '100.64.0.5:1': Connection refused\n") // exit code 0, like adb
	case "-s 100.64.0.5:41237 shell pm path dev.orbit":
		fmt.Print("package:/data/app/~~a==/dev.orbit-b==/base.apk\n")
	case "-s 100.64.0.6:41237 shell pm path dev.orbit":
		os.Exit(1) // not installed: no output
	default:
		fmt.Fprintln(os.Stderr, "error: unknown command")
		os.Exit(1)
	}
	os.Exit(0)
}

func fakeExec(t *testing.T) (Exec, string) {
	log := filepath.Join(t.TempDir(), "log")
	return func(ctx context.Context, name string, args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, os.Args[0], append([]string{"-test.run=^TestHelperADB$", "--"}, args...)...)
		cmd.Env = append(os.Environ(), "ORBIT_FAKE_ADB=1", "ORBIT_FAKE_LOG="+log)
		return cmd
	}, log
}

func TestClient(t *testing.T) {
	ex, log := fakeExec(t)
	c := Client{Path: "/fake/adb", Exec: ex}
	ctx := context.Background()
	if v, err := c.Version(ctx); err != nil || v != "35.0.2-12147458" {
		t.Errorf("version: %q %v", v, err)
	}
	if err := c.Pair(ctx, "100.64.0.5:37099", "123456"); err != nil {
		t.Errorf("pair: %v", err)
	}
	if err := c.Pair(ctx, "100.64.0.5:37099", "654321"); err == nil || !strings.Contains(err.Error(), "wrong pairing code") {
		t.Errorf("pair, wrong code: %v", err)
	}
	if err := c.Connect(ctx, "100.64.0.5:41237"); err != nil {
		t.Errorf("connect: %v", err)
	}
	if err := c.Connect(ctx, "100.64.0.5:41238"); err != nil {
		t.Errorf("already connected: %v", err)
	}
	if err := c.Connect(ctx, "100.64.0.5:1"); err == nil || !strings.Contains(err.Error(), "couldn't connect") {
		t.Errorf("refused (exit 0): %v", err)
	}
	if p, err := c.PackagePath(ctx, "100.64.0.5:41237"); err != nil || p != "/data/app/~~a==/dev.orbit-b==/base.apk" {
		t.Errorf("pm path: %q %v", p, err)
	}
	if _, err := c.PackagePath(ctx, "100.64.0.6:41237"); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("not installed: %v", err)
	}
	// nothing malformed ever reaches adb
	for _, err := range []error{c.Pair(ctx, "100.64.0.5:37099", "12345;"), c.Pair(ctx, "x;reboot:1", "123456"), c.Connect(ctx, "1.2.3.4:5555 x"),
		c.Disconnect(ctx, "$(id):1")} {
		if err == nil {
			t.Error("bad argument accepted")
		}
	}
	if _, err := c.PackagePath(ctx, "-s"); err == nil {
		t.Error("bad serial accepted")
	}
	b, _ := os.ReadFile(log)
	want := "version\npair 100.64.0.5:37099 123456\npair 100.64.0.5:37099 654321\nconnect 100.64.0.5:41237\nconnect 100.64.0.5:41238\nconnect 100.64.0.5:1\n" +
		"-s 100.64.0.5:41237 shell pm path dev.orbit\n-s 100.64.0.6:41237 shell pm path dev.orbit\n"
	if string(b) != want {
		t.Errorf("adb ran:\n%s\nwant\n%s", b, want)
	}
	if _, err := (Client{Exec: ex}).Version(ctx); err == nil {
		t.Error("no adb: no error")
	}
}

func TestPushAndPackage(t *testing.T) {
	for _, n := range []string{"photo.jpg", "Résumé 2026.pdf", "a", "x (2).tar.gz", "日本語.txt", "it's ok & $fine;.txt"} {
		if !ValidName(n) || !ValidPushTarget(DownloadDir+n) {
			t.Errorf("%q refused", n)
		}
	}
	for _, n := range []string{"", ".", "..", ".hidden", "-rf", "a/b", `a\b`, "a\nb", "a\x00", "trail.", "trail ", "a:b", "a*b", "a?b", `a"b`, "a‮b",
		strings.Repeat("x", MaxNameBytes+1), "\xff.txt"} {
		if ValidName(n) {
			t.Errorf("%q accepted", n)
		}
	}
	for _, p := range []string{"/sdcard/Download/", "/sdcard/Download/../x", "/sdcard/DCIM/x.jpg", "/sdcard/Download/a/b", "sdcard/Download/x", "/data/local/tmp/x"} {
		if ValidPushTarget(p) {
			t.Errorf("target %q accepted", p)
		}
	}
	args, err := PushArgs("100.64.0.1:5555", "/tmp/orbit/push-1", "/sdcard/Download/a b.jpg")
	if err != nil || !slices.Equal(args, []string{"-s", "100.64.0.1:5555", "push", "/tmp/orbit/push-1", "/sdcard/Download/a b.jpg"}) {
		t.Errorf("push args %q %v", args, err)
	}
	for _, c := range [][3]string{
		{"x;reboot", "/tmp/f", "/sdcard/Download/a"}, {"100.64.0.1:5555", "relative", "/sdcard/Download/a"}, {"100.64.0.1:5555", "/tmp/../etc/passwd", "/sdcard/Download/a"},
		{"100.64.0.1:5555", "/tmp/f\n", "/sdcard/Download/a"}, {"100.64.0.1:5555", "/tmp/f", "/sdcard/a"}, {"100.64.0.1:5555", "/tmp/f", "/sdcard/Download/.x"},
	} {
		if a, err := PushArgs(c[0], c[1], c[2]); err == nil {
			t.Errorf("push %q accepted: %q", c, a)
		}
	}
	for _, p := range []string{"com.android.chrome", "org.telegram.messenger", "a.b", "com.Foo_bar.app2"} {
		if !ValidPackage(p) {
			t.Errorf("package %q refused", p)
		}
	}
	for _, p := range []string{"", "chrome", "com..x", ".com.x", "com.x.", "com.1x", "com.x;reboot", "com.x y", "com.ü", "com.x\n", "com/x", strings.Repeat("a.", 130) + "b"} {
		if ValidPackage(p) {
			t.Errorf("package %q accepted", p)
		}
	}
	if l := lastLine("[ 10%] /sdcard/Download/x\nadb: error: failed to copy 'x' to '/sdcard/Download/x': remote No space left on device\n\n"); !strings.HasSuffix(l, "No space left on device") {
		t.Errorf("lastLine %q", l)
	}
}

func TestLostCrashed(t *testing.T) {
	for _, s := range []string{"* daemon not running; starting now at tcp:5037", "error: device '100.1.2.3:5555' not found", "error: device offline", "error: no devices/emulators found"} {
		if !Lost(s) {
			t.Errorf("Lost(%q) = false", s)
		}
	}
	for _, s := range []string{"Segmentation fault", "/system/bin/sh: screenrecord: not found", ""} {
		if Lost(s) {
			t.Errorf("Lost(%q) = true", s)
		}
	}
	if !Crashed("Segmentation fault ") || Crashed("Time limit must be between 1 and 180 seconds") {
		t.Error("Crashed")
	}
}
