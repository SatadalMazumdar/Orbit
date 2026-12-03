// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import "golang.org/x/sys/windows/registry"

// OSPerms reports the Windows privacy switches Orbit depends on: microphone access for desktop apps (a remote mic
// from this PC) and notifications (left-behind alerts, security prompts, calls). Reading the
// registry never prompts; a missing value is Windows' default (on).
func OSPerms() []OSPerm {
	const store = `Software\Microsoft\Windows\CurrentVersion\CapabilityAccessManager\ConsentStore\microphone`
	mic := regString(registry.LOCAL_MACHINE, store, "Value") != "Deny" && // "Microphone access" for this device
		regString(registry.CURRENT_USER, store, "Value") != "Deny" && // "Microphone access" for you
		regString(registry.CURRENT_USER, store+`\NonPackaged`, "Value") != "Deny" // "Let desktop apps access your microphone"
	toasts, err := regInt(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\PushNotifications`, "ToastEnabled")
	return []OSPerm{
		{ID: "mic", Label: "Microphone access for desktop apps", Why: "Use this PC’s microphone from your other devices", Granted: mic},
		{ID: "notifications", Label: "Notifications", Why: "Left-behind alerts, calls and security prompts pop up here", Granted: err != nil || toasts != 0},
	}
}

// osPermPage is the Settings page of each permission.
var osPermPage = map[string]string{
	"mic":           "ms-settings:privacy-microphone",
	"notifications": "ms-settings:notifications",
}

// OpenOSPerm opens the Settings page where id is turned on.
func OpenOSPerm(id string) error {
	u, ok := osPermPage[id]
	if !ok {
		return ErrUnsupported
	}
	return shellOpen(u, "")
}

func regString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue(name)
	return v
}

func regInt(root registry.Key, path, name string) (uint64, error) {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return 0, err
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue(name)
	return v, err
}
