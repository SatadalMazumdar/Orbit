// SPDX-License-Identifier: GPL-3.0-or-later

package vault

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func open(t *testing.T) *Vault {
	t.Helper()
	v, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCleanPath(t *testing.T) {
	good := map[string]string{"a/b.md": "a/b.md", "/a\\b.md/": "a/b.md", "Notes/Day 1.md": "Notes/Day 1.md", "": ""}
	for in, want := range good {
		if got, err := CleanPath(in); err != nil || got != want {
			t.Errorf("CleanPath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"../x.md", "a/../../x", ".obsidian/x", "a/.git", "a:b.md", "con.md", "LPT1", "a /b", "a./b", "x\x00y"} {
		if _, err := CleanPath(bad); err == nil {
			t.Errorf("CleanPath(%q) accepted", bad)
		}
	}
}

func TestFrontMatterRoundTrip(t *testing.T) {
	src := "---\ntitle: Hello\ntags:\n  - one\n  - two/sub\ncount: 3\ndone: false\nempty:\nnested:\n  a: 1\n  b: 2\nlist: [x, \"y, z\", 4]\n---\n# Heading\n\nBody #three and `#notatag`\n"
	lines, body := splitFrontMatter(src)
	fm := parseFrontMatter(lines)
	m := fm.asMap()
	if m["title"] != "Hello" || m["count"] != 3.0 || m["done"] != false || m["empty"] != nil {
		t.Fatalf("scalars: %#v", m)
	}
	if !reflect.DeepEqual(m["tags"], []any{"one", "two/sub"}) || !reflect.DeepEqual(m["list"], []any{"x", "y, z", 4.0}) {
		t.Fatalf("lists: %#v %#v", m["tags"], m["list"])
	}
	if m["nested"] != "a: 1\nb: 2" {
		t.Fatalf("nested kept raw: %#v", m["nested"])
	}
	tags := noteTags(&fm, body)
	if !reflect.DeepEqual(tags, []string{"one", "two/sub", "three"}) {
		t.Fatalf("tags %v", tags)
	}
	out := SetProps(src, map[string]any{"count": 4, "status": "in progress", "done": nil, "when": "12"})
	l2, b2 := splitFrontMatter(out)
	fm2 := parseFrontMatter(l2)
	m2 := fm2.asMap()
	if m2["count"] != 4.0 || m2["status"] != "in progress" || m2["when"] != "12" || m2["nested"] != "a: 1\nb: 2" {
		t.Fatalf("after SetProps: %#v\n%s", m2, out)
	}
	if _, ok := m2["done"]; ok {
		t.Fatal("done not removed")
	}
	if b2 != body {
		t.Fatalf("body changed: %q", b2)
	}
	// untouched lines stay exactly as written
	keep := "---\n# a comment\nversion: 1.10\ncode: 007\n\"a: b\": x\nother: y\n---\nbody\n"
	if got := SetProps(keep, map[string]any{"other": "z"}); got != "---\n# a comment\nversion: 1.10\ncode: 007\n\"a: b\": x\nother: z\n---\nbody\n" {
		t.Fatalf("verbatim: %q", got)
	}
	if got := SetProps("---\n---\nbody\n", map[string]any{"a": 1}); got != "---\na: 1\n---\nbody\n" {
		t.Fatalf("empty block: %q", got)
	}
	if got := SetProps("plain\n", map[string]any{"a": "b"}); got != "---\na: b\n---\nplain\n" {
		t.Fatalf("new front matter: %q", got)
	}
}

func TestNotesLinksBacklinks(t *testing.T) {
	v := open(t)
	if _, err := v.Write("Projects/Orbit.md", "# Orbit\nSee [[Ideas]] and [[Daily/2026-11-14|today]] and [spec](Specs/Spec%20One.md).\n#project", IfNew); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Write("Ideas.md", "ideas", IfNew); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Write("Daily/2026-11-14.md", "today", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Write("Specs/Spec One.md", "spec", ""); err != nil {
		t.Fatal(err)
	}
	n, err := v.Read("projects/orbit.md") // case-insensitive lookup
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "Orbit" || !reflect.DeepEqual(n.Tags, []string{"project"}) {
		t.Fatalf("note %+v", n)
	}
	want := []Link{{"Ideas", "Ideas.md"}, {"Daily/2026-11-14", "Daily/2026-11-14.md"}, {"Specs/Spec One.md", "Specs/Spec One.md"}}
	if !reflect.DeepEqual(n.Links, want) {
		t.Fatalf("links %+v", n.Links)
	}
	idea, _ := v.Read("Ideas.md")
	if len(idea.Backlinks) != 1 || idea.Backlinks[0].Path != "Projects/Orbit.md" {
		t.Fatalf("backlinks %+v", idea.Backlinks)
	}
	// optimistic concurrency
	if _, err := v.Write("Ideas.md", "x", "deadbeef"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale hash: %v", err)
	}
	if _, err := v.Write("Ideas.md", "x", IfNew); !errors.Is(err, ErrExists) {
		t.Fatalf("IfNew: %v", err)
	}
	if _, err := v.Write("Ideas.md", "ideas v2", idea.Hash); err != nil {
		t.Fatal(err)
	}
	// append
	a, err := v.Append("Inbox.md", "- first")
	if err != nil || a.Content != "- first\n" {
		t.Fatalf("append new: %q %v", a.Content, err)
	}
	a, _ = v.Append("Inbox.md", "- second")
	if a.Content != "- first\n- second\n" {
		t.Fatalf("append: %q", a.Content)
	}
	// moving a folder rewrites links inside it too
	v.Write("Folder/A.md", "see [[Folder/B]]", "")
	v.Write("Folder/B.md", "b", "")
	if err := v.Move("Folder", "Moved"); err != nil {
		t.Fatal(err)
	}
	if a, _ := v.Read("Moved/A.md"); a.Content != "see [[Moved/B]]" {
		t.Fatalf("link in moved folder: %q", a.Content)
	}
	// move rewrites path links
	if err := v.Move("Daily/2026-11-14.md", "Journal/2026-11-14.md"); err != nil {
		t.Fatal(err)
	}
	n, _ = v.Read("Projects/Orbit.md")
	if !strings.Contains(n.Content, "[[Journal/2026-11-14|today]]") {
		t.Fatalf("not rewritten: %s", n.Content)
	}
	// delete goes to the trash
	if err := v.Delete("Ideas.md"); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Read("Ideas.md"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
	trash, _ := filepath.Glob(filepath.Join(v.Root(), TrashDir, "*", "Ideas.md"))
	if len(trash) != 1 {
		t.Fatal("not in the trash")
	}
	for _, e := range v.List() {
		if strings.HasPrefix(e.Path, ".") {
			t.Fatalf("hidden listed: %s", e.Path)
		}
	}
}

func TestExternalEditsSeen(t *testing.T) {
	v := open(t)
	v.Write("a.md", "one", "")
	os.WriteFile(filepath.Join(v.Root(), "b.md"), []byte("# Bee\nbuzz"), 0o644)
	v.Rescan()
	n, err := v.Read("b.md")
	if err != nil || n.Title != "Bee" {
		t.Fatalf("%+v %v", n, err)
	}
	if hits := v.Search("buzz", SearchOpts{}); len(hits) != 1 || hits[0].Path != "b.md" {
		t.Fatalf("hits %+v", hits)
	}
}

func TestSearch(t *testing.T) {
	v := open(t)
	v.Write("Recipes/Pasta.md", "---\ntags: [food]\n---\n# Pasta carbonara\nEggs, pecorino, guanciale.", "")
	v.Write("Recipes/Salad.md", "# Salad\nLettuce and #food #quick", "")
	v.Write("Work/Meeting.md", "# Standup\nDiscussed the pasta budget.", "")
	v.PutFile("Files/pasta-photo.jpg", strings.NewReader("jpg"), false)
	hits := v.Search("pasta", SearchOpts{})
	if len(hits) != 3 || hits[0].Path != "Recipes/Pasta.md" {
		t.Fatalf("pasta: %+v", hits)
	}
	if hits := v.Search("pas", SearchOpts{Notes: true}); len(hits) != 2 { // prefix while typing
		t.Fatalf("prefix: %+v", hits)
	}
	if hits := v.Search("tag:food", SearchOpts{}); len(hits) != 2 {
		t.Fatalf("tag: %+v", hits)
	}
	if hits := v.Search("#quick", SearchOpts{}); len(hits) != 1 || hits[0].Path != "Recipes/Salad.md" {
		t.Fatalf("#tag: %+v", hits)
	}
	if hits := v.Search("pasta in:Work", SearchOpts{}); len(hits) != 1 || hits[0].Path != "Work/Meeting.md" {
		t.Fatalf("in: %+v", hits)
	}
	if hits := v.Search(`"pasta budget"`, SearchOpts{}); len(hits) != 1 {
		t.Fatalf("phrase: %+v", hits)
	}
	if hits := v.Search("pasta -budget", SearchOpts{Notes: true}); len(hits) != 1 {
		t.Fatalf("not: %+v", hits)
	}
	if hits[0].Snippet == "" {
		t.Fatal("no snippet")
	}
	tags := v.Tags()
	if len(tags) != 2 || tags[0] != (TagCount{"food", 2}) {
		t.Fatalf("tags %+v", tags)
	}
}

func TestDatabases(t *testing.T) {
	v := open(t)
	db, err := v.CreateDB("Databases/Tasks", Schema{Name: "Tasks", Fields: []Field{
		{Name: "status", Type: "select", Options: []string{"todo", "doing", "done"}},
		{Name: "priority", Type: "number"}, {Name: "due", Type: "date"}, {Name: "labels", Type: "tags"}, {Name: "urgent", Type: "bool"}}})
	if err != nil {
		t.Fatal(err)
	}
	if db.Fields[3].Type != FMulti || db.Fields[4].Type != FCheckbox {
		t.Fatalf("types %+v", db.Fields)
	}
	if _, err := v.CreateDB("X", Schema{Name: "X", Fields: []Field{{Name: "title"}}}); err == nil {
		t.Fatal("built-in field name accepted")
	}
	add := func(title string, props map[string]any) Note {
		n, err := v.AddRow("Databases/Tasks", title, props, "details")
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	a := add("Ship notes", map[string]any{"status": "doing", "priority": "1", "due": "2026-11-20", "labels": "orbit, notes", "urgent": "true"})
	add("Write docs", map[string]any{"status": "todo", "priority": 2.0, "due": "2026-11-25"})
	add("Ship notes", map[string]any{"status": "done", "priority": 3})
	if a.Props["priority"] != 1.0 || a.Props["urgent"] != true || !reflect.DeepEqual(a.Props["labels"], []any{"orbit", "notes"}) {
		t.Fatalf("coerced %#v", a.Props)
	}
	dbs := v.DBs()
	if len(dbs) != 1 || dbs[0].Rows != 3 {
		t.Fatalf("dbs %+v", dbs)
	}
	rows, err := v.QueryDB("Databases/Tasks", Query{Where: []Filter{{Field: "status", Op: "ne", Value: "done"}}, Sort: []Sort{{Field: "priority"}}})
	if err != nil || len(rows) != 2 || rows[0].Title != "Ship notes" || rows[1].Title != "Write docs" {
		t.Fatalf("query %+v %v", rows, err)
	}
	rows, _ = v.QueryDB("Databases/Tasks", Query{Where: []Filter{{Field: "labels", Op: "contains", Value: "orbit"}}})
	if len(rows) != 1 {
		t.Fatalf("contains %+v", rows)
	}
	rows, _ = v.QueryDB("Databases/Tasks", Query{Where: []Filter{{Field: "due", Op: "lt", Value: "2026-11-21"}}})
	if len(rows) != 1 {
		t.Fatalf("date lt %+v", rows)
	}
	rows, _ = v.QueryDB("Databases/Tasks", Query{Where: []Filter{{Field: "status", Op: "in", Value: []any{"todo", "done"}}}, Sort: []Sort{{Field: "priority", Desc: true}}})
	if len(rows) != 2 || rows[0].Props["priority"] != 3.0 {
		t.Fatalf("in %+v", rows)
	}
	body := "new page"
	u, err := v.UpdateRow(a.Path, map[string]any{"status": "done", "urgent": nil}, &body, "")
	if err != nil || u.Props["status"] != "done" || u.Props["urgent"] != nil || !strings.HasSuffix(u.Content, "\nnew page\n") {
		t.Fatalf("update %+v %v", u, err)
	}
	if _, ok := u.Props["urgent"]; ok {
		t.Fatal("urgent not removed")
	}
}

func fst(path, hash string, mtime int64) FileState {
	return FileState{Path: path, Hash: hash, Mtime: mtime}
}

func TestPlan(t *testing.T) {
	local := []FileState{fst("same.md", "s", 1), fst("mine.md", "m2", 5), fst("theirs.md", "t1", 1), fst("both.md", "bL", 10),
		fst("both2.md", "cL", 20), fst("delthere.md", "d1", 1), fst("editdel.md", "e2", 3), fst("new-here.md", "n", 1), fst("First.md", "f1", 1)}
	remote := []FileState{fst("same.md", "s", 1), fst("mine.md", "m1", 1), fst("theirs.md", "t2", 9), fst("both.md", "bR", 11),
		fst("both2.md", "cR", 19), fst("deledit.md", "x2", 4), fst("new-there.md", "q", 1), fst("first.md", "f2", 2)}
	base := map[string]string{"same.md": "s", "mine.md": "m1", "theirs.md": "t1", "both.md": "b0", "both2.md": "c0",
		"delthere.md": "d1", "editdel.md": "e1", "deledit.md": "x1"}
	ops, nb := Plan(local, remote, base)
	got := map[string]string{}
	for _, o := range ops {
		got[o.Path] = o.Kind
	}
	want := map[string]string{"theirs.md": OpGet, "both.md": OpConflict, "delthere.md": OpDelete, "deledit.md": OpGet,
		"new-there.md": OpGet, "first.md": OpGet} // First.md and first.md are two files
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ops %v", got)
	}
	wantBase := map[string]string{"same.md": "s", "mine.md": "m1", "both2.md": "c0", "editdel.md": "e1"}
	if !reflect.DeepEqual(nb, wantBase) {
		t.Fatalf("base %v", nb)
	}
	// a file one side can't read right now is left alone, never deleted
	ops3, nb3 := Plan([]FileState{fst("locked.md", Unknown, 1)}, nil, map[string]string{"locked.md": "h"})
	if len(ops3) != 0 || nb3["locked.md"] != "h" {
		t.Fatalf("unknown hash: %v %v", ops3, nb3)
	}
	// the other side decides the same conflicts the same way
	ops2, _ := Plan(remote, local, base)
	for _, o := range ops2 {
		if o.Path == "both.md" {
			t.Fatalf("both sides think they lose %s", o.Path)
		}
		if o.Path == "both2.md" && o.Kind != OpConflict {
			t.Fatalf("both2 on the other side: %s", o.Kind)
		}
	}
}

// TestSyncConverges runs the pull protocol between two vaults until nothing changes.
func TestSyncConverges(t *testing.T) {
	a, b := open(t), open(t)
	baseAB, baseBA := map[string]string{}, map[string]string{}
	pull := func(dst, src *Vault, base map[string]string, who string) (map[string]string, int) {
		lm, _ := dst.Manifest()
		rm, _ := src.Manifest()
		ops, nb := Plan(lm, rm, base)
		for _, op := range ops {
			var err error
			switch op.Kind {
			case OpDelete:
				err = dst.ApplyDelete(op)
			default:
				f, _, oerr := src.OpenFile(op.Remote.Path)
				if oerr != nil {
					t.Fatal(oerr)
				}
				tmp, derr := dst.Download(f, op.Remote.Hash)
				f.Close()
				if derr != nil {
					t.Fatal(derr)
				}
				if op.Kind == OpGet {
					err = dst.ApplyGet(op, tmp)
				} else {
					_, err = dst.ApplyConflict(op, who, tmp)
				}
			}
			if err != nil {
				t.Fatalf("%s %s: %v", op.Kind, op.Path, err)
			}
			nb[op.Path] = op.Base
		}
		return nb, len(ops)
	}
	settle := func() {
		for i := 0; i < 6; i++ {
			var n1, n2 int
			baseAB, n1 = pull(a, b, baseAB, "B")
			baseBA, n2 = pull(b, a, baseBA, "A")
			if n1+n2 == 0 {
				ma, _ := a.Manifest()
				mb, _ := b.Manifest()
				if !reflect.DeepEqual(hashes(ma), hashes(mb)) {
					t.Fatalf("settled but different:\n%v\n%v", ma, mb)
				}
				return
			}
		}
		t.Fatal("never settled")
	}
	a.Write("one.md", "from a", "")
	b.PutFile("Files/pic.png", strings.NewReader("png"), false)
	settle()
	if n, err := b.Read("one.md"); err != nil || n.Content != "from a" {
		t.Fatalf("b one.md: %+v %v", n, err)
	}
	// edit on b, delete on a
	b.Write("one.md", "edited on b", "")
	a.Delete("Files/pic.png")
	settle()
	if n, _ := a.Read("one.md"); n.Content != "edited on b" {
		t.Fatalf("a one.md: %q", n.Content)
	}
	if _, err := b.FileInfo("Files/pic.png"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("pic not deleted on b: %v", err)
	}
	// both edit: newer wins, one conflict copy
	a.Write("one.md", "a's edit", "")
	time.Sleep(20 * time.Millisecond)
	b.Write("one.md", "b's later edit", "")
	settle()
	na, _ := a.Read("one.md")
	if na.Content != "b's later edit" {
		t.Fatalf("winner: %q", na.Content)
	}
	conflicts := 0
	for _, e := range a.List() {
		if strings.Contains(e.Path, "(conflict") {
			conflicts++
		}
	}
	if conflicts != 1 {
		t.Fatalf("conflict copies: %d %+v", conflicts, a.List())
	}
}

func hashes(m []FileState) map[string]string {
	out := map[string]string{}
	for _, f := range m {
		out[strings.ToLower(f.Path)] = f.Hash
	}
	return out
}
