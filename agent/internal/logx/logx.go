// SPDX-License-Identifier: GPL-3.0-or-later

// Package logx sends the standard logger to DataDir/orbit.log, rotated at 1 MB (one old file kept).
package logx

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"
)

const MaxSize = 1 << 20

// Writer is a size-rotating log file: path → path.1 when the next write would exceed max.
type Writer struct {
	mu   sync.Mutex
	path string
	max  int64
	f    *os.File
	size int64
}

func NewWriter(path string, max int64) *Writer { return &Writer{path: path, max: max} }

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f != nil && w.size > 0 && w.size+int64(len(p)) > w.max {
		w.f.Close()
		w.f = nil
		os.Remove(w.path + ".1")
		os.Rename(w.path, w.path+".1")
	}
	if w.f == nil {
		if err := w.open(); err != nil {
			return 0, err
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	w.f = f
	w.size = 0
	if st, err := f.Stat(); err == nil {
		w.size = st.Size()
	}
	return nil
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// tee writes to the file and best-effort to stderr (a GUI-subsystem exe may have no valid stderr).
type tee struct{ file, extra io.Writer }

func (t tee) Write(p []byte) (int, error) {
	t.extra.Write(p)
	return t.file.Write(p)
}

// Init points the standard logger at dir/orbit.log (and stderr when asked). The file is opened lazily,
// so an unwritable dir only loses file logging.
func Init(dir string, stderr bool) io.Closer {
	w := NewWriter(filepath.Join(dir, "orbit.log"), MaxSize)
	var out io.Writer = w
	if stderr {
		out = tee{w, os.Stderr}
	}
	log.SetOutput(out)
	log.SetFlags(log.LstdFlags)
	return w
}
