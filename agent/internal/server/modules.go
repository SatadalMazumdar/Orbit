// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"net/http"
	"slices"
	"strings"
)

// Optional modules (docs/V3-API.md section 5): calls, notifications, remote. Off = hidden from UIs and the
// module's routes answer 403 {"error":"module off"}. labs.screen gates screen view/control the same way (404).

// moduleOn reports whether module name ("calls", "notifications", "remote") is on (config "modules").
func (s *Server) moduleOn(name string) bool { return s.cfg.Get().Modules.On(name) }

// labOn reports whether experimental feature name ("screen") is on (config "labs").
func (s *Server) labOn(name string) bool {
	switch name {
	case "screen":
		return s.cfg.Get().Labs.Screen
	}
	return false
}

// requireModule wraps h so it answers 403 while module name is off.
func (s *Server) requireModule(name string, h http.Handler) http.Handler {
	return s.requireAnyModule(h, name)
}

// requireAnyModule wraps h so it answers 403 while every one of names is off (SMS threads serve both the calls
// and the notifications module).
func (s *Server) requireAnyModule(h http.Handler, names ...string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !slices.ContainsFunc(names, s.moduleOn) {
			writeErr(w, http.StatusForbidden, "module off")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// screenPath: a screen view/control route, here or proxied to another PC (/api/screen/…,
// /api/devices/{id}/screen/…). They all answer 404 while labs.screen is off.
func screenPath(p string) bool {
	if strings.HasPrefix(p, "/api/screen/") {
		return true
	}
	rest, ok := strings.CutPrefix(p, "/api/devices/")
	if !ok {
		return false
	}
	_, sub, ok := strings.Cut(rest, "/")
	return ok && (sub == "screen" || strings.HasPrefix(sub, "screen/"))
}
