// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"net/http"
	"slices"
	"strings"
)

// Screen shares for the dashboard's banner (PROTOCOL 19.6): which paired devices hold a screen session on this PC
// right now, and the same "Stop" as the topmost native banner. Local session only.

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/screen/shares", s.localOnly(s.getShares))
		s.mux.Handle("DELETE /api/screen/shares", s.localOnly(s.deleteShares))
	})
}

type shareView struct {
	Device    string `json:"device"`
	Name      string `json:"name"`
	Control   bool   `json:"control"`
	Streaming bool   `json:"streaming"`
}

// getShares: GET /api/screen/shares → {"shares":[{device,name,control,streaming}]} (other devices only, by name).
func (s *Server) getShares(w http.ResponseWriter, r *http.Request) {
	out := []shareView{}
	s.screenMu.Lock()
	for _, ss := range s.ext().screen.byHash {
		if !ss.local {
			out = append(out, shareView{Device: ss.device, Name: ss.name, Control: ss.control, Streaming: ss.streaming})
		}
	}
	s.screenMu.Unlock()
	slices.SortFunc(out, func(a, b shareView) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, map[string][]shareView{"shares": out})
}

// deleteShares: DELETE /api/screen/shares — ends every screen session (the banner's Stop).
func (s *Server) deleteShares(w http.ResponseWriter, r *http.Request) {
	s.StopScreenSessions()
	ok(w)
}
