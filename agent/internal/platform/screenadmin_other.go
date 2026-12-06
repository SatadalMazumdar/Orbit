// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows || store

package platform

import (
	"io"
	"time"
)

// No elevated screen helper here (PROTOCOL 48.4): not Windows, or the Store build (its package can't register a
// SYSTEM task).

func ScreenAdminSupported() bool { return false }
func ScreenAdminInstalled() bool { return false }
func InstallScreenAdmin() error  { return ErrScreenAdminUnsupported }
func UninstallScreenAdmin() error {
	return ErrScreenAdminUnsupported
}
func StartScreenAdmin() error { return ErrScreenAdminUnsupported }
func DialScreenAdmin(timeout time.Duration) (io.ReadWriteCloser, error) {
	return nil, ErrScreenAdminUnsupported
}
func ScreenAdminInstallTask(user, client string) error { return ErrScreenAdminUnsupported }
func ScreenAdminRemoveTask() error                     { return ErrScreenAdminUnsupported }
func ScreenAdminLaunch(client string) error            { return ErrScreenAdminUnsupported }
func ScreenAdminListen(client string) (ScreenAdminListener, error) {
	return nil, ErrScreenAdminUnsupported
}
func ScreenAdminLog() func() { return func() {} }
