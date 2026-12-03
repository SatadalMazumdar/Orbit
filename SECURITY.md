# Security policy

Orbit can lock, shut down and (optionally) remotely control your devices, so security reports get the highest
priority.

## Reporting a vulnerability

**Report privately through GitHub private security advisories. Never open a public issue for a vulnerability.**

1. Open the repository's **Security** tab → **Report a vulnerability** (this creates a private advisory that only
   you and the maintainers can see).
2. Include:
   - the Orbit version (`Orbit.exe version` / `orbit version`, or the phone app's *Settings → About*) and the OS
     version;
   - what an attacker needs (same tailnet? same Wi-Fi? a paired device? a local user account? Bluetooth range?);
   - steps or a proof of concept, and the impact you see.

Please don't put vulnerability details in public issues, discussions, pull requests or commits before a fix is
released. If private reporting isn't available on the repository for some reason, open an issue titled
"Security contact" **without any details** and we will set up a private advisory for you.

## What to expect

- **First response within 7 days** of your report.
- We confirm the issue, agree on severity with you, and work on a fix in the private advisory.
- We publish the advisory (with a CVE where it applies) when the fixed release is out, and credit you unless you
  prefer not to be named.
- Please give us 90 days, or until a fix ships if that's sooner, before publishing details yourself.

## Supported versions

Only the **latest release** receives security fixes. Older versions are not patched; update to the latest release
on Windows, Android, Ubuntu Linux and macOS. The iPhone app is experimental: reports are welcome and fixed in the
latest build only.

## Scope

In scope: the desktop agent on Windows, Ubuntu Linux and macOS (agent, dashboard, installer and packages), the
Android app (both the GitHub and Play builds), the experimental iPhone app, the protocol
(`docs/PROTOCOL.md`), and the build and release signing scripts.

Especially interesting:

- anything that lets a device that is **not paired**, or not on your own Tailscale account, run an action, read
  data, or pair silently;
- the home-network listener or discovery running on a network you didn't trust (for example a café Wi-Fi with the
  same name as yours), or an unpaired device on your home network learning more than "Orbit runs here";
- escaping a paired device's permissions (allow / ask / deny), or a remote device making a prompt look like a local
  one;
- remote control outside the intended scope: phone → PC control over anything other than Tailscale or your home
  network, phone → phone control, or PC → phone control other than through ADB;
- a local, unprivileged process abusing Orbit (named pipe, D-Bus, toast activation, loopback API, files it opens)
  to do something the user didn't ask for;
- Orbit changing the system in a way that isn't listed in [docs/TRANSPARENCY.md](docs/TRANSPARENCY.md) or isn't
  undone by uninstall.

Out of scope: attacks that need an already compromised Tailscale account, admin/root on the PC, or physical access
to an unlocked device; denial of service from devices you paired yourself; antivirus false positives (see
[docs/TRANSPARENCY.md](docs/TRANSPARENCY.md#why-antivirus-might-still-warn); tell us in a normal issue).

By design: screenshots saved on a phone go to its public `Pictures/Orbit` folder, readable by any app with photo
access.

## Verifying releases

Every release publishes `SHA256SUMS`: check a download against it before you install it. Orbit doesn't update
itself; each device installs new versions by hand from the release page, the Microsoft Store or Google Play. The
release signing keys (Android keystore, Authenticode, Apple) are never in this repository; release builds load them
from the build machine or CI secrets. Forks sign with their own keys (see
[CONTRIBUTING.md](CONTRIBUTING.md#signing-your-own-builds)).
