// SPDX-License-Identifier: GPL-3.0-or-later

package model

import "time"

// MsgPhotosReq asks one phone for a page of its photos, one photo, or to delete some (PROTOCOL 45); body
// PhotosReqBody. Only a PC sends it, for the user at that PC (origin "local"). It expires from the inbox after
// 2 min, like ring: a phone that comes back later has nobody waiting for the answer.
const MsgPhotosReq = "photos_req"

// Photo request operations (PROTOCOL 45.1).
const (
	PhotosList   = "list"
	PhotosGet    = "get"
	PhotosDelete = "delete"
)

// Photo filters (PROTOCOL 45.1).
var PhotoFilters = []string{"all", "camera", "screenshots", "videos"}

// PhotosReqBody is the body of a photos_req message.
type PhotosReqBody struct {
	Req    string   `json:"req"`              // 16 hex; the phone answers POST /api/phone/photos/{req}
	Op     string   `json:"op"`               // list | get | delete
	Before string   `json:"before,omitempty"` // list: the previous page's next ("" = newest)
	Limit  int      `json:"limit,omitempty"`  // list: items per page
	Filter string   `json:"filter,omitempty"` // list: all | camera | screenshots | videos
	ID     string   `json:"id,omitempty"`     // get: the photo
	View   bool     `json:"view,omitempty"`   // get: a copy a browser shows (JPEG for HEIC, DNG…), not the original
	IDs    []string `json:"ids,omitempty"`    // delete
}

// PhotoItem is one photo or video in a page (PROTOCOL 45.2).
type PhotoItem struct {
	ID    string    `json:"id"` // "i<MediaStore id>" (image) or "v<id>" (video)
	Name  string    `json:"name"`
	Mime  string    `json:"mime,omitempty"`
	W     int       `json:"w,omitempty"`
	H     int       `json:"h,omitempty"`
	Size  int64     `json:"size,omitempty"`
	Taken time.Time `json:"taken"`
	Video bool      `json:"video,omitempty"`
	DurMs int64     `json:"durMs,omitempty"`
	Album string    `json:"album,omitempty"`
	Thumb []byte    `json:"thumb,omitempty"` // base64 JPEG from the phone; never sent on to the dashboard
	HasTh bool      `json:"hasThumb,omitempty"`
}

// PhotosReply is what a phone posts back for a list or delete request, or for any request it refuses.
type PhotosReply struct {
	Items   []PhotoItem `json:"items,omitempty"`
	Next    string      `json:"next,omitempty"`
	Deleted []string    `json:"deleted,omitempty"`
	Error   string      `json:"error,omitempty"`
	Status  int         `json:"status,omitempty"` // with error: 403 not shared, 409 not now, 404 gone, 501 unsupported
}
