// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package platform

import (
	"context"
)

// PairedBluetooth lists the Bluetooth devices paired with this PC (battery or not) and whether each is
// connected right now. Same SetupAPI query as Accessories.
func PairedBluetooth(ctx context.Context) ([]BTDevice, error) {
	rows, err := btRows(ctx)
	if err != nil {
		return nil, err
	}
	return pairedFrom(rows), nil
}
