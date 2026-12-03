// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type fakeInfo struct {
	dir  bool
	size int64
	mode fs.FileMode
}

func (i fakeInfo) Name() string       { return "f" }
func (i fakeInfo) Size() int64        { return i.size }
func (i fakeInfo) Mode() fs.FileMode  { return i.mode }
func (i fakeInfo) ModTime() time.Time { return time.Time{} }
func (i fakeInfo) IsDir() bool        { return i.dir }
func (i fakeInfo) Sys() any           { return nil }

func fakeStat(files map[string]fakeInfo) func(string) (os.FileInfo, error) {
	return func(p string) (os.FileInfo, error) {
		if i, ok := files[filepath.Base(p)]; ok {
			return i, nil
		}
		return nil, errors.New("not found")
	}
}

// `send` takes a valid device, text and/or existing regular files (≤ 32, ≤ 8 GB each) or folders.
func TestParseSendArgs(t *testing.T) {
	stat := fakeStat(map[string]fakeInfo{
		"a.txt": {size: 3}, "b.pdf": {size: 8 << 30}, "big.iso": {size: 8<<30 + 1}, "Photos": {dir: true, mode: fs.ModeDir},
		"pipe": {mode: fs.ModeNamedPipe},
	})
	abs := func(n string) string { p, _ := filepath.Abs(n); return p }
	job, err := parseSendArgs([]string{"--device", "phone1", "a.txt", "b.pdf", "a.txt"}, stat)
	if err != nil || job.Device != "phone1" || len(job.Files) != 2 || job.Files[0] != abs("a.txt") {
		t.Fatalf("files: %+v %v", job, err)
	}
	if job, err := parseSendArgs([]string{"--device", "phone1", "Photos"}, stat); err != nil || len(job.Files) != 1 {
		t.Fatalf("folder: %+v %v", job, err)
	}
	if job, err := parseSendArgs([]string{"--device=dev:1", "--text", "https://example.com"}, stat); err != nil || job.Text != "https://example.com" {
		t.Fatalf("text: %+v %v", job, err)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"a.txt"}, "missing"},
		{[]string{"--device", "bad id", "a.txt"}, "device id"},
		{[]string{"--device", "x;calc", "a.txt"}, "device id"},
		{[]string{"--device", "phone1"}, "nothing to send"},
		{[]string{"--device", "phone1", "--text", "  "}, "blank"},
		{[]string{"--device", "phone1", "--text", strings.Repeat("x", 1<<20+1)}, "1 MB"},
		{[]string{"--device", "phone1", "big.iso"}, "8 GB"},
		{[]string{"--device", "phone1", "pipe"}, "not a file"},
		{[]string{"--device", "phone1", "missing.txt"}, "can't be found"},
		{[]string{"--device", "phone1", "--bogus"}, "not defined"},
	} {
		if _, err := parseSendArgs(c.args, stat); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.args, err, c.want)
		}
	}
	many := []string{"--device", "phone1"}
	for i := range 33 {
		many = append(many, filepath.Join("d", strings.Repeat("x", i+1)))
	}
	if _, err := parseSendArgs(many, func(string) (os.FileInfo, error) { return fakeInfo{}, nil }); err == nil || !strings.Contains(err.Error(), "at most 32") {
		t.Fatalf("33 files: %v", err)
	}
}

// A job file is read once, checked again, and stale ones are swept.
func TestSendJobFile(t *testing.T) {
	dir := t.TempDir()
	stat := fakeStat(map[string]fakeInfo{"a.txt": {size: 1}})
	a, _ := filepath.Abs("a.txt")
	id, err := writeSendJob(dir, sendReq{Device: "phone1", Files: []string{a}})
	if err != nil || !validJobID(id) {
		t.Fatalf("write: %q %v", id, err)
	}
	if st, _ := os.Stat(filepath.Join(dir, id+".json")); runtime.GOOS != "windows" && st.Mode().Perm()&0o077 != 0 { // Windows: no POSIX modes (the folder's ACL)
		t.Fatalf("job file mode %v", st.Mode())
	}
	job, err := takeSendJob(dir, id, time.Now(), stat)
	if err != nil || job.Device != "phone1" || len(job.Files) != 1 {
		t.Fatalf("take: %+v %v", job, err)
	}
	if _, err := takeSendJob(dir, id, time.Now(), stat); err == nil {
		t.Fatal("a job ran twice")
	}
	for _, bad := range []string{"../../x", "ABCDEF0123456789", "short", strings.Repeat("g", 16)} {
		if _, err := takeSendJob(dir, bad, time.Now(), stat); err == nil {
			t.Fatalf("job id %q accepted", bad)
		}
	}
	// A job that fails the checks in the running copy (edited on disk) is refused.
	id, _ = writeSendJob(dir, sendReq{Device: "bad id", Text: "x"})
	if _, err := takeSendJob(dir, id, time.Now(), stat); err == nil {
		t.Fatal("bad job accepted")
	}
	// Stale jobs are swept.
	old, _ := writeSendJob(dir, sendReq{Device: "phone1", Text: "x"})
	if _, err := takeSendJob(dir, old, time.Now().Add(sendJobMaxAge+time.Minute), stat); err == nil {
		t.Fatal("stale job ran")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("left behind: %d", len(entries))
	}
}

// The pipe answers "send <id>" only once a server runs; other commands aren't its business.
func TestSendPipe(t *testing.T) {
	if _, handled := sendPipe("show"); handled {
		t.Fatal("took another command")
	}
	if resp, handled := sendPipe("send 0123456789abcdef"); !handled || resp != "not ready" {
		t.Fatalf("no server: %q %v", resp, handled)
	}
	if n := len("send " + strings.Repeat("a", 16)); n > 120 {
		t.Fatalf("pipe line %d bytes", n)
	}
}
