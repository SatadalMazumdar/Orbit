// SPDX-License-Identifier: GPL-3.0-or-later

package cocoa

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

// The scripts here talk to no app: they only compute a value, return raw data or raise an error.

func TestScriptText(t *testing.T) {
	s := NewScript(`return "or" & "bit " & (40 + 2)`)
	for range 3 { // compiled once, run many times
		got, err := s.Text(5 * time.Second)
		if err != nil || got != "orbit 42" {
			t.Fatalf("Text = %q, %v; want \"orbit 42\"", got, err)
		}
	}
}

func TestScriptData(t *testing.T) {
	got, err := NewScript(`return «data JPEGFFD8FFE0»`).Data(5 * time.Second)
	if err != nil || !bytes.Equal(got, []byte{0xFF, 0xD8, 0xFF, 0xE0}) {
		t.Fatalf("Data = %x, %v; want ffd8ffe0", got, err)
	}
}

func TestScriptErrors(t *testing.T) {
	if _, err := NewScript(`error "no track" number 42`).Text(5 * time.Second); err == nil ||
		!strings.Contains(err.Error(), "no track") || !strings.Contains(err.Error(), "42") {
		t.Fatalf("a script error = %v; want its message and number", err)
	}
	if _, err := NewScript(`set to to`).Text(5 * time.Second); err == nil {
		t.Fatal("a script that doesn't compile ran")
	}
}

func TestScriptFromManyGoroutines(t *testing.T) {
	s := NewScript(`return "x"`)
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, err := s.Text(5 * time.Second); err != nil || got != "x" {
				t.Errorf("Text = %q, %v", got, err)
			}
		}()
	}
	wg.Wait()
}
