// SPDX-License-Identifier: GPL-3.0-or-later

package vault

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"
)

func TestImportName(t *testing.T) {
	cases := map[string]string{
		"Export/Page 0123456789abcdef0123456789abcdef.md": "Export/Page.md",
		"a\\b c.png":          "a/b c.png",
		".obsidian/app.json":  "",
		"__MACOSX/x":          "",
		"notes/../../evil.md": "",
		"Folder 0123456789abcdef0123456789abcdef/x.md": "Folder/x.md",
		"what?.md": "what.md",
	}
	for in, want := range cases {
		if got := ImportName(in); got != want {
			t.Errorf("ImportName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImportZip(t *testing.T) {
	v := open(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	const id = "0123456789abcdef0123456789abcdef"
	add("Export/Home "+id+".md", "# Home\nSee [Plans](Home%20"+id+"/Plans%20"+id+".md)")
	add("Export/Home "+id+"/Plans "+id+".md", "plans")
	add("Export/.obsidian/workspace.json", "{}")
	add("Export/pic.png", "png")
	zw.Close()
	v.PutFile("Imported/pic.png", strings.NewReader("x"), false) // the name is taken
	res, err := v.ImportZip(bytes.NewReader(buf.Bytes()), int64(buf.Len()), "Imported")
	if err != nil || res.Imported != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	n, err := v.Read("Imported/Home.md")
	if err != nil || !strings.Contains(n.Content, "(Home/Plans.md)") || n.Links[0].Path != "Imported/Home/Plans.md" {
		t.Fatalf("home %+v %v", n, err)
	}
	if _, err := v.FileInfo("Imported/pic 2.png"); err != nil {
		t.Fatalf("taken name not avoided: %v", err)
	}
	if _, err := v.ImportZip(strings.NewReader("nope"), 4, "X"); err == nil {
		t.Fatal("not a zip accepted")
	}
}

func TestImportNotionDatabase(t *testing.T) {
	v := open(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, body string) {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	const id = "0123456789abcdef0123456789abcdef"
	add("Export/Tasks "+id+".csv", "\ufeffName,Status,Due,Done,Points,Tags\nShip notes,Doing,\"November 14, 2026\",No,3,\"orbit, notes\"\nWrite docs,Todo,\"November 20, 2026\",Yes,1,orbit\nPlan,Todo,,No,2,\n")
	add("Export/Tasks "+id+"/Ship notes "+id+".md", "# Ship notes\n\nDetails here.")
	zw.Close()
	res, err := v.ImportZip(bytes.NewReader(buf.Bytes()), int64(buf.Len()), "Notion")
	if err != nil || res.Databases != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	db, err := v.DB("Notion/Tasks")
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]string{}
	for _, f := range db.Fields {
		types[f.Name] = f.Type
	}
	want := map[string]string{"Status": FSelect, "Due": FDate, "Done": FCheckbox, "Points": FNumber, "Tags": FMulti}
	for k, w := range want {
		if types[k] != w {
			t.Errorf("%s: %s, want %s", k, types[k], w)
		}
	}
	rows, _ := v.QueryDB("Notion/Tasks", Query{Sort: []Sort{{Field: "Points"}}})
	if len(rows) != 3 || rows[2].Title != "Ship notes" || rows[2].Props["Due"] != "2026-11-14" || rows[0].Props["Done"] != true {
		t.Fatalf("rows %+v", rows)
	}
	if n, _ := v.Read("Notion/Tasks/Ship notes.md"); !strings.Contains(n.Content, "Details here.") {
		t.Fatalf("page kept: %q", n.Content)
	}
}
