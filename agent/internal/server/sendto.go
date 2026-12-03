// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"errors"
	"net/http"
	"strings"

	"orbit/internal/model"
)

// Send to a device (PROTOCOL 27.3): the tray's "Send clipboard to…" submenu, the island shortcut send:<device>,
// Explorer's "Send to" entries and `Orbit.exe send` all end here, on the user's behalf at this PC (origin
// "local"). Text goes as a clipboard Msg (a lone http(s) link as a link: the device shows Open), files the way
// the dashboard sends them: copied into this agent's uploads (FilesDir, 2 h) and announced with a share Msg
// that names this agent as "via".

// SendTarget is a paired device things can be sent to.
type SendTarget struct {
	ID, Name, Kind string
	Online         bool
}

var errUnknownTarget = errors.New("that device isn't paired with this PC")

// maxSendFiles bounds one send (Explorer passes every selected file).
const maxSendFiles = 32

// SendTargets are the paired phones and PCs (not this PC, not accessories) in Jump List order: online first.
// PCs need the token this PC holds for them.
func (s *Server) SendTargets() []SendTarget {
	cfg := s.cfg.Get()
	var out []SendTarget
	for _, d := range s.JumpDevices() {
		rec, ok := cfg.Device(d.ID)
		if !ok || rec.Agent() && rec.OutToken == "" || d.ID == cfg.ID {
			continue
		}
		out = append(out, SendTarget{ID: d.ID, Name: strings.TrimSpace(d.Name), Kind: d.Kind, Online: d.Online})
	}
	return out
}

func (s *Server) sendTarget(id string) (SendTarget, error) {
	for _, t := range s.SendTargets() {
		if t.ID == id {
			return t, nil
		}
	}
	return SendTarget{}, errUnknownTarget
}

// sendTextMsg sends text to a device: a lone http(s) link as a link, anything else as a clip.
func (s *Server) sendTextMsg(to, text string) {
	if t := strings.TrimSpace(text); httpURL(t) && !strings.ContainsAny(t, " \t\r\n") {
		s.send(withOrigin(s.newMsg(model.MsgShare, to, model.ShareBody{Kind: "url", URL: t}), model.OriginLocal))
		return
	}
	s.send(withOrigin(s.newMsg(model.MsgClipboard, to, model.ClipboardBody{Text: text, Sensitive: s.sensitiveClip(text)}), model.OriginLocal))
}

// SendClipboardTo sends this PC's clipboard text (≤ 1 MB) to one paired device.
func (s *Server) SendClipboardTo(id string) (SendTarget, error) {
	t, err := s.sendTarget(id)
	if err != nil {
		return t, err
	}
	text, aerr := s.clipboardText()
	if aerr != nil && aerr.code == http.StatusBadRequest { // no text: its image (PROTOCOL 41)
		if sent, err := s.sendClipboardImageTo(model.OriginLocal, t.ID); sent || err != nil {
			return t, err
		}
	}
	if aerr != nil {
		return t, errors.New(aerr.msg)
	}
	s.sendTextMsg(t.ID, text)
	return t, nil
}

// SendTextTo sends text (≤ 1 MB) to one paired device.
func (s *Server) SendTextTo(id, text string) (SendTarget, error) {
	t, err := s.sendTarget(id)
	if err != nil {
		return t, err
	}
	switch {
	case strings.TrimSpace(text) == "":
		return t, errors.New("there is no text to send")
	case len(text) > maxClipboard:
		return t, errors.New("the text is larger than 1 MB")
	}
	s.sendTextMsg(t.ID, text)
	return t, nil
}
