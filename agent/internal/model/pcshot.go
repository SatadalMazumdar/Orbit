// SPDX-License-Identifier: GPL-3.0-or-later

package model

// MsgPCShot hands one screenshot taken on a PC to the phone chosen in the PC's settings (PROTOCOL 31.1); body
// PCShotBody. The bytes are staged like a shared file: the phone fetches GET /api/files/{fileId} from Via.
const MsgPCShot = "pc_shot"

// PCShotBody is the body of a pc_shot message.
type PCShotBody struct {
	Name   string `json:"name"`   // "Screenshot 2026-11-05 013210.png"
	Size   int64  `json:"size"`   // bytes
	SHA256 string `json:"sha256"` // hex, of the bytes
	Mime   string `json:"mime"`   // image/png | image/jpeg
	FileID string `json:"fileId"`
	Via    string `json:"via"` // the agent holding the file (this PC)
}

// MsgPhoneShot announces a screenshot one phone sends to another through a PC both are paired with (PROTOCOL 31.4,
// the fallback when the phone link can't carry it): body {"name","size","sha256","mime"} (PCShotBody's fields),
// followed by the bytes as a normal share file Msg. Only phones send it, only to another paired phone.
const MsgPhoneShot = "phone_shot"
