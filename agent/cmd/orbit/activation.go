// SPDX-License-Identifier: GPL-3.0-or-later

package main

import "strings"

// activationArgs maps the command lines Windows starts the Microsoft Store package with as the toast click
// activator's COM server (the manifest's com:ExeServer Arguments "-ToastActivated"; COM may add "-Embedding") to a
// start in the tray: the click itself then arrives over COM once the activator is registered (toast_windows.go).
// A lone tel: / callto: URI (a protocol activation without the manifest's "dial" parameter) becomes
// `dial <uri>`. Any other command line is returned unchanged.
func activationArgs(args []string) []string {
	if len(args) == 0 {
		return args
	}
	if l := strings.ToLower(args[0]); len(args) == 1 && (strings.HasPrefix(l, "tel:") || strings.HasPrefix(l, "callto:")) {
		return []string{"dial", args[0]}
	}
	for _, a := range args {
		switch strings.ToLower(a) {
		case "-toastactivated", "-embedding", "/embedding":
		default:
			return args
		}
	}
	return []string{"--background"}
}
