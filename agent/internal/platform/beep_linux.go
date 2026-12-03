// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package platform

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"
)

var alertBeep struct {
	sync.Mutex
	stop context.CancelFunc
}

// StartAlertBeep loops the beep (beep.go, from a file in DataDir) through pw-play or paplay until StopAlertBeep.
func StartAlertBeep() {
	alertBeep.Lock()
	defer alertBeep.Unlock()
	if alertBeep.stop != nil {
		return
	}
	player := soundPlayer()
	f := filepath.Join(DataDir(), "alert-beep.wav")
	if player == "" || os.WriteFile(f, alertBeepWAV(), 0o600) != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	alertBeep.stop = cancel
	go func() {
		for ctx.Err() == nil {
			if exec.CommandContext(ctx, player, playArgs(player, f)...).Run() != nil && ctx.Err() == nil {
				time.Sleep(1500 * time.Millisecond)
			}
		}
	}()
}

func StopAlertBeep() {
	alertBeep.Lock()
	defer alertBeep.Unlock()
	if alertBeep.stop != nil {
		alertBeep.stop()
		alertBeep.stop = nil
	}
}
