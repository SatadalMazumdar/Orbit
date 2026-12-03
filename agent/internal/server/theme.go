// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"fmt"
	"net/http"
	"slices"

	"orbit/internal/config"
	"orbit/internal/platform"
)

// Theme (PROTOCOL 34): "theme" in PUT /api/config {"mode","palette"}; the islands follow it at once. "system" takes
// the OS accent colour (GET /api/app/accent, local), read again whenever the theme is applied.

var (
	systemAccent = platform.SystemAccent // injectable for tests
	setTheme     = platform.SetTheme
)

func init() {
	extraRoutes = append(extraRoutes, func(s *Server) {
		s.mux.Handle("GET /api/app/accent", s.localOnly(s.getAccent))
		s.cfg.Watch(func(old, new config.Config) {
			if old.Theme != new.Theme {
				s.applyTheme()
			}
		})
		s.applyTheme()
	})
}

// themeAccent is the theme's accent as 0xRRGGBB; false = Orbit's own.
func themeAccent(t config.Theme) (uint32, bool) {
	switch p := t.PaletteOf(); p {
	case "mono":
		return 0, false
	case "system":
		return systemAccent()
	default:
		return config.PaletteAccent[p], true
	}
}

// applyTheme hands the theme to the native islands.
func (s *Server) applyTheme() {
	if s.opt.Demo {
		return
	}
	t := s.cfg.Get().Theme
	a, ok := themeAccent(t)
	setTheme(t.ModeOf(), a, ok)
}

// getAccent: GET /api/app/accent → {"system":"#rrggbb"|""} — the OS accent for Settings → Appearance (re-applied
// to the islands too, so a changed Windows colour follows when the dashboard looks).
func (s *Server) getAccent(w http.ResponseWriter, r *http.Request) {
	out := ""
	if a, ok := systemAccent(); ok {
		out = fmt.Sprintf("#%06x", a&0xFFFFFF)
	}
	s.applyTheme()
	writeJSON(w, http.StatusOK, map[string]string{"system": out})
}

// themePut is "theme" in PUT /api/config. Absent members stay as they are.
type themePut struct {
	Mode    *string `json:"mode"`
	Palette *string `json:"palette"`
}

func (p *themePut) check() string {
	switch {
	case p == nil:
	case p.Mode != nil && !slices.Contains(config.ThemeModes, *p.Mode):
		return `theme.mode must be "system", "dark" or "light"`
	case p.Palette != nil && !slices.Contains(config.ThemePalettes, *p.Palette):
		return "theme.palette: unknown palette"
	}
	return ""
}

func (p *themePut) apply(c *config.Theme) {
	if p == nil {
		return
	}
	if p.Mode != nil {
		c.Mode = *p.Mode
	}
	if p.Palette != nil {
		c.Palette = *p.Palette
	}
}
