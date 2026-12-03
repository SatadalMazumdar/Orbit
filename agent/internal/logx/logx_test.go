// SPDX-License-Identifier: GPL-3.0-or-later

package logx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orbit.log")
	w := NewWriter(path, 100)
	defer w.Close()
	line := strings.Repeat("a", 39) + "\n"
	for i := 0; i < 3; i++ { // 40, 80, then 120 > 100 → rotate before the third write
		if _, err := w.Write([]byte(line)); err != nil {
			t.Fatal(err)
		}
	}
	cur, _ := os.ReadFile(path)
	old, _ := os.ReadFile(path + ".1")
	if len(cur) != 40 || len(old) != 80 {
		t.Fatalf("current=%d old=%d", len(cur), len(old))
	}
}
