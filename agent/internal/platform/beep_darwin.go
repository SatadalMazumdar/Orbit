// SPDX-License-Identifier: GPL-3.0-or-later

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

// StartAlertBeep loops the beep through afplay (from a temp file) until StopAlertBeep.
func StartAlertBeep() {
	alertBeep.Lock()
	defer alertBeep.Unlock()
	if alertBeep.stop != nil {
		return
	}
	f := filepath.Join(os.TempDir(), "orbit-alert-beep.wav")
	if os.WriteFile(f, alertBeepWAV(), 0o600) != nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	alertBeep.stop = cancel
	go func() {
		for ctx.Err() == nil {
			if exec.CommandContext(ctx, "/usr/bin/afplay", f).Run() != nil && ctx.Err() == nil {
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
