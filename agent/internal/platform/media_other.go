// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows && !darwin && !linux

package platform

import "time"

func NowPlaying(artKey string) (*MediaInfo, error)        { return nil, ErrUnsupported }
func MediaControl(action string, pos time.Duration) error { return ErrUnsupported }
