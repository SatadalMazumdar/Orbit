// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package tray

var quit = make(chan struct{})

func Run(h Handler) {
	if h.OnReady != nil {
		h.OnReady()
	}
	<-quit
}
func SetTooltip(text string)   {}
func SetScenes(scenes []Scene) {}
func SetSendTargets([]Target)  {}
func SetNotifications(int)     {}
func SetSearchKey(string)      {}
func SetRing([]byte, string)   {}
func Quit() {
	select {
	case <-quit:
	default:
		close(quit)
	}
}
