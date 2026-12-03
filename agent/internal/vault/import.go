// SPDX-License-Identifier: GPL-3.0-or-later

package vault

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Bulk import (docs/NOTES.md 3): a .zip (an Obsidian vault, a Notion export, any folder) unpacked under one vault
// folder, never over an existing file. Notion's 32-hex page ids are taken out of names and links.

const (
	maxImportFiles = 20000
	maxImportBytes = 4 << 30 // unpacked
)

// Skipped is an entry of an import that wasn't stored.
type Skipped struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ImportResult is what an import did.
type ImportResult struct {
	Folder    string    `json:"folder"`
	Imported  int       `json:"imported"`
	Databases int       `json:"databases"` // Notion databases turned into Orbit databases
	Skipped   []Skipped `json:"skipped"`
}

var (
	notionID     = regexp.MustCompile(` [0-9a-f]{32}(\.[A-Za-z0-9]+)?$`)
	notionLinkID = regexp.MustCompile(`(%20| )[0-9a-f]{32}(\.md|\.csv|/|\))`)
)

// ImportName cleans one relative path of an import: each segment made storable, Notion ids dropped. "" = skip
// (hidden files, macOS resource forks, Obsidian's settings).
func ImportName(rel string) string {
	rel = strings.ReplaceAll(rel, "\\", "/")
	var segs []string
	for _, s := range strings.Split(rel, "/") {
		if s == "" || s == "." {
			continue
		}
		if s == ".." || strings.HasPrefix(s, ".") || s == "__MACOSX" {
			return ""
		}
		if m := notionID.FindStringSubmatchIndex(s); m != nil {
			s = s[:m[0]] + s[m[0]+33:]
		}
		ext := path.Ext(s)
		if len(ext) > 12 || strings.ContainsAny(ext, " ") {
			ext = ""
		}
		stem := SafeName(strings.TrimSuffix(s, ext))
		ext = strings.Map(func(c rune) rune {
			if c == '.' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
				return c
			}
			return -1
		}, ext)
		segs = append(segs, stem+ext)
	}
	if len(segs) == 0 {
		return ""
	}
	p, err := CleanPath(strings.Join(segs, "/"))
	if err != nil {
		return ""
	}
	return p
}

// ImportZip unpacks the zip at r (size bytes) under folder.
func (v *Vault) ImportZip(r io.ReaderAt, size int64, folder string) (ImportResult, error) {
	folder, err := CleanPath(folder)
	if err != nil || folder == "" {
		return ImportResult{}, ErrBadPath
	}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return ImportResult{}, fmt.Errorf("%w: not a .zip file", ErrBadPath)
	}
	res := ImportResult{Folder: folder, Skipped: []Skipped{}}
	notion := false
	for _, f := range zr.File {
		if notionID.MatchString(strings.TrimSuffix(path.Base(f.Name), "/")) {
			notion = true
			break
		}
	}
	// a zip holding one top folder (most exports): its contents go straight into folder
	prefix := commonTop(zr.File)
	var total uint64
	var csvs []string
	for i, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if i >= maxImportFiles {
			res.Skipped = append(res.Skipped, Skipped{f.Name, "too many files (20 000 at most)"})
			continue
		}
		rel := ImportName(strings.TrimPrefix(f.Name, prefix))
		if rel == "" {
			continue // hidden, settings, resource forks: silently
		}
		if f.UncompressedSize64 > MaxFile {
			res.Skipped = append(res.Skipped, Skipped{f.Name, "bigger than 512 MB"})
			continue
		}
		if total += f.UncompressedSize64; total > maxImportBytes {
			res.Skipped = append(res.Skipped, Skipped{f.Name, "the import is over 4 GB"})
			continue
		}
		dst, err := v.FreeName(folder + "/" + rel)
		if err != nil {
			res.Skipped = append(res.Skipped, Skipped{f.Name, "no free name"})
			continue
		}
		rc, err := f.Open()
		if err != nil {
			res.Skipped = append(res.Skipped, Skipped{f.Name, "can't be read: " + err.Error()})
			continue
		}
		var body io.Reader = io.LimitReader(rc, int64(f.UncompressedSize64)+1)
		if notion && isNote(dst) && f.UncompressedSize64 <= MaxNote {
			b, rerr := io.ReadAll(body)
			if rerr == nil && utf8.Valid(b) {
				b = []byte(notionLinkID.ReplaceAllString(string(b), "$2"))
			}
			body = strings.NewReader(string(b))
		}
		_, err = v.PutFile(dst, body, true)
		rc.Close()
		if err != nil {
			reason := err.Error()
			if errors.Is(err, ErrTooBig) {
				reason = "bigger than 512 MB"
			}
			res.Skipped = append(res.Skipped, Skipped{f.Name, reason})
			continue
		}
		res.Imported++
		if notion && strings.EqualFold(path.Ext(dst), ".csv") {
			csvs = append(csvs, dst)
		}
	}
	for _, c := range csvs {
		if n, err := v.notionDB(c); err == nil && n > 0 {
			res.Databases++
		}
	}
	return res, nil
}

// notionDB turns a Notion database export (Tasks.csv or Tasks_all.csv next to the Tasks/ folder of row pages)
// into an Orbit database: the CSV's columns become fields, each row's values the properties of its page (a page
// is created for rows without one). It returns the rows set.
func (v *Vault) notionDB(csvPath string) (int, error) {
	stem := strings.TrimSuffix(csvPath, path.Ext(csvPath))
	dir := strings.TrimSuffix(stem, "_all")
	if it, err := v.FileInfo(dir); err != nil || it.Kind != "folder" {
		if _, err := v.DB(dir); err != nil { // no row pages: the CSV alone becomes the database
			if err := v.Mkdir(dir); err != nil {
				return 0, err
			}
		}
	}
	if _, err := v.DB(dir); err == nil {
		return 0, ErrExists // done already (Tasks.csv and Tasks_all.csv both present)
	}
	f, _, err := v.OpenFile(csvPath)
	if err != nil {
		return 0, err
	}
	rows, err := csv.NewReader(bomless(f)).ReadAll()
	f.Close()
	if err != nil || len(rows) < 1 || len(rows[0]) < 1 {
		return 0, fmt.Errorf("%s: not a table", csvPath)
	}
	head := rows[0]
	var fields []Field
	for c := 1; c < len(head); c++ {
		var col []string
		for _, r := range rows[1:] {
			if c < len(r) {
				col = append(col, r[c])
			}
		}
		fields = append(fields, inferField(strings.TrimSpace(head[c]), col))
	}
	sch := Schema{Name: path.Base(dir), Description: "Imported from Notion", Fields: fields}
	if _, err := v.CreateDB(dir, sch); err != nil {
		// a field name Orbit reserves (title, path…) or a duplicate: keep the columns as plain properties
		if _, err := v.CreateDB(dir, Schema{Name: sch.Name, Description: sch.Description}); err != nil {
			return 0, err
		}
	}
	n := 0
	for _, r := range rows[1:] {
		if len(r) == 0 || strings.TrimSpace(r[0]) == "" {
			continue
		}
		props := map[string]any{}
		for c := 1; c < len(head) && c < len(r); c++ {
			if val := notionValue(fields[c-1], r[c]); val != nil {
				props[fields[c-1].Name] = val
			}
		}
		page := dir + "/" + SafeName(r[0]) + ".md"
		if _, err := v.Read(page); err == nil {
			_, err = v.UpdateRow(page, props, nil, "")
			if err == nil {
				n++
			}
			continue
		}
		if _, err := v.AddRow(dir, r[0], props, ""); err == nil {
			n++
		}
	}
	return n, nil
}

func bomless(r io.Reader) io.Reader {
	b := make([]byte, 3)
	n, _ := io.ReadFull(r, b)
	if n == 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return r
	}
	return io.MultiReader(bytes.NewReader(b[:n]), r)
}

var notionDateLayouts = []string{"January 2, 2006 3:04 PM", "January 2, 2006", "2006/01/02", "2006-01-02", "2006-01-02T15:04"}

func notionDate(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, " → "); i >= 0 { // a range: its start
		s = s[:i]
	}
	if i := strings.Index(s, " ("); i >= 0 { // "(GMT+5:30)"
		s = s[:i]
	}
	for _, l := range notionDateLayouts {
		if t, err := time.Parse(l, s); err == nil {
			if strings.Contains(l, "15") || strings.Contains(l, "3:04") {
				return t.Format("2006-01-02T15:04"), true
			}
			return t.Format("2006-01-02"), true
		}
	}
	return "", false
}

// inferField guesses a column's type from its values.
func inferField(name string, vals []string) Field {
	f := Field{Name: name, Type: FText}
	if name == "" {
		f.Name = "column"
	}
	var nonEmpty []string
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			nonEmpty = append(nonEmpty, v)
		}
	}
	if len(nonEmpty) == 0 {
		return f
	}
	all := func(ok func(string) bool) bool {
		for _, v := range nonEmpty {
			if !ok(v) {
				return false
			}
		}
		return true
	}
	switch {
	case all(func(v string) bool { return v == "Yes" || v == "No" }):
		f.Type = FCheckbox
	case all(func(v string) bool { _, ok := num(v); return ok }):
		f.Type = FNumber
	case all(func(v string) bool { _, ok := notionDate(v); return ok }):
		f.Type = FDate
	case all(func(v string) bool { return strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") }):
		f.Type = FURL
	default:
		distinct := map[string]bool{}
		multi := false
		for _, v := range nonEmpty {
			for _, part := range strings.Split(v, ", ") {
				distinct[part] = true
			}
			multi = multi || strings.Contains(v, ", ")
		}
		if len(distinct) <= 25 && len(distinct) < len(nonEmpty) || multi && len(distinct) <= 50 {
			f.Type = FSelect
			if multi {
				f.Type = FMulti
			}
			for _, v := range nonEmpty {
				for _, part := range strings.Split(v, ", ") {
					if !slices.Contains(f.Options, part) {
						f.Options = append(f.Options, part)
					}
				}
			}
		}
	}
	return f
}

func notionValue(f Field, s string) any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	switch f.Type {
	case FCheckbox:
		return s == "Yes"
	case FNumber:
		n, _ := num(s)
		return n
	case FDate:
		d, _ := notionDate(s)
		return d
	case FMulti:
		var out []any
		for _, p := range strings.Split(s, ", ") {
			out = append(out, p)
		}
		return out
	}
	return s
}

// commonTop is "name/" when every entry of the zip lies under one top folder, else "".
func commonTop(files []*zip.File) string {
	top := ""
	for _, f := range files {
		n := strings.TrimLeft(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if strings.HasPrefix(n, "__MACOSX/") {
			continue
		}
		i := strings.IndexByte(n, '/')
		if i < 0 {
			return ""
		}
		if top == "" {
			top = n[:i+1]
		} else if n[:i+1] != top {
			return ""
		}
	}
	return top
}
