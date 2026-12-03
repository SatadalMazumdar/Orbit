# Orbit on Linux (Ubuntu)

Orbit's desktop agent runs on Ubuntu 22.04 LTS and 24.04 LTS (amd64 and arm64), on GNOME or KDE Plasma, under
Wayland or X11. Other Debian-based distributions should work with the `.deb`; other distributions can try the
AppImage. What works and what doesn't on Linux: [FEATURES.md → Linux feature matrix](FEATURES.md#linux-feature-matrix).

Building the packages yourself: [packaging/linux/README.md](../packaging/linux/README.md).

## 1. Install Tailscale

Orbit's devices talk over [Tailscale](https://tailscale.com/download/linux). Install it, then sign in with the same
account as your phone and your other PCs:

```sh
curl -fsSL https://tailscale.com/install.sh | sh
sudo tailscale up
```

Orbit uses the `tailscale` command (`tailscale status`, `tailscale whois`) to find your devices and to check that a
request comes from a device on **your own** Tailscale account. Without Tailscale, phones can still reach the PC over
the home network if you turn that on in Orbit (Settings → Connections).

## 2. Install the .deb

Download `orbit_<version>_amd64.deb` (or `_arm64.deb`) and `SHA256SUMS-linux` from the release, check it, and
install it with apt so the recommended packages come along:

```sh
sha256sum -c --ignore-missing SHA256SUMS-linux
sudo apt install ./orbit_<version>_amd64.deb
```

The package installs `/usr/bin/orbit`, an app menu entry, a `tel:` link handler and a systemd **user** service. It
does not start Orbit for anyone and needs no root at run time.

The recommended packages (installed by default by apt) are what Orbit uses for each feature: the desktop portals,
GStreamer with PipeWire (screen view), `wl-clipboard` and `xclip` (clipboard), `pipewire-pulse` or
`pulseaudio-utils` and `wireplumber` (volume and outputs), `zenity` (dialogs) and the AppIndicator extension (tray
icon on GNOME). Optional: `ffmpeg` and `xdotool` (screen view and control on X11), `power-profiles-daemon` (power
saver).

## 3. Start Orbit at login

Each user who wants Orbit turns it on for themselves:

```sh
systemctl --user enable --now orbit
```

That is the same as Orbit's own *Start at login* switch and `orbit install`. Or just open **Orbit** from the app
menu. The tray icon shows in the top bar (on plain GNOME without Ubuntu's AppIndicator extension there is no tray
icon; open the dashboard from the app menu instead). The dashboard opens in a Chromium-family browser's app window
when one is installed (Chrome, Chromium, Edge, Brave…), else in your default browser.

Then pair your phone and other PCs as on Windows: *Pair a device* in the dashboard shows a code and a QR code.

## 4. Firewall (ufw)

Orbit listens on TCP port 17800, on loopback and your Tailscale addresses only. Ubuntu's firewall, ufw, is off by
default. If it is **on** when you install the package, the package adds one rule that lets only your tailnet in:

```sh
sudo ufw allow in on tailscale0 to any port 17800 proto tcp comment 'Orbit (Tailscale only)'
```

If you turn ufw on later, run that line yourself (Orbit's setup page offers to do it, with your admin password).
`sudo apt purge orbit` deletes the rule; `sudo apt remove orbit` keeps it. The package never turns ufw on or off.

The home-network connection (off by default) uses TCP and UDP port 17801. If you use it with ufw on, allow that port
from your LAN yourself; Orbit adds no rule for it on Linux. It runs only on a network you trusted in Settings →
Connections, recognised by your router's MAC address and address range (from `/proc/net/route` and
`/proc/net/arp`), not by the adapter name: trusting `wlan0` no longer trusts every Wi-Fi. If you trusted a network
before 4.9, trust it once more there (PROTOCOL 20.1).

## 5. Screen view and remote control: the permission prompts

Screen view is in **Settings → Labs**; another device viewing or controlling this PC also needs *Allow screen
control* on. Each session asks you on this PC first (Allow / Deny), and a notification shows while the screen is
shared.

On **Wayland** (Ubuntu's default) Orbit can't read the screen or move the pointer by itself. It asks the desktop
through xdg-desktop-portal, and the desktop shows its own dialog: *"Orbit wants to share your screen / control your
desktop"*. Pick the monitors and allow it.

- Orbit keeps the portal's restore token (`~/.local/share/orbit/screen-portal.json`) so the dialog normally shows
  only once.
- On Ubuntu 22.04 the RemoteDesktop portal can't remember the choice (that needs xdg-desktop-portal 1.17+), so the
  dialog shows for every new session, unless the optional uinput rule below is on: then Orbit asks only for screen
  sharing once and sends input through uinput.
- To reset the choice, delete `~/.local/share/orbit/screen-portal.json` and restart Orbit.
- Stopping the share from the desktop's own indicator ends the session.

On **X11** there is no prompt from the desktop: frames come from `ffmpeg` (or GStreamer) and input from `xdotool`.
Install both for screen control on X11. Orbit's own Allow / Deny prompt still comes first.

## 6. Optional: the uinput rule (input without the RemoteDesktop portal)

Orbit types and clicks through the RemoteDesktop portal. Where that portal is missing (some desktops), or on Ubuntu
22.04 to avoid the dialog on every session, Orbit can send input through the kernel's `/dev/uinput` instead. Normal
users can't open it, and the package does **not** change that. To allow it:

```sh
sudo cp /usr/share/orbit/60-orbit-uinput.rules /etc/udev/rules.d/
sudo udevadm control --reload-rules && sudo udevadm trigger --name-match=uinput
```

**The trade-off:** the rule gives the user logged in at the screen write access to `/dev/uinput`. Then *any*
program you run, not just Orbit, can create a virtual keyboard or mouse and type and click as you, without the
desktop asking. Only turn it on if you need it. uinput types US-layout keys only.

To undo it:

```sh
sudo rm /etc/udev/rules.d/60-orbit-uinput.rules
sudo udevadm control --reload-rules && sudo udevadm trigger --name-match=uinput
```

## 7. AppImage

For distributions without dpkg, `Orbit-<version>-x86_64.AppImage` (or `-aarch64`) is the same agent:

```sh
chmod +x Orbit-<version>-x86_64.AppImage
./Orbit-<version>-x86_64.AppImage
```

The AppImage adds no systemd unit, no `tel:` handler, no ufw rule and no udev rule. *Start at login* (or
`./Orbit-….AppImage install`) copies Orbit to `~/.local/bin/orbit` and adds a user unit in
`~/.config/systemd/user/orbit.service`. Install the tools listed in step 2 yourself.

## Agents on a server without a desktop

On a headless server, VM or Raspberry Pi whose AI agents should reach you through Orbit on your PC, install only the
program: `sudo apt install --no-install-recommends ./orbit_<version>_arm64.deb` (or `_amd64`), and don't enable the
service. `orbit agent-pair`, `orbit mcp --remote` and `orbit hook --remote` run without a desktop, tray or GUI
libraries ([README → Agents on another machine](../README.md#agents-on-another-machine), PROTOCOL 46).

## Updates

Orbit doesn't update itself (on any platform). A new `.deb` updates with `sudo apt install ./orbit_<new>_amd64.deb`; an
AppImage is replaced by downloading the new one.

## Uninstall

```sh
systemctl --user disable --now orbit   # each user who turned it on
sudo apt remove orbit                  # keeps the ufw rule
sudo apt purge orbit                   # also deletes the ufw rule
```

Your settings and pairings stay in your home folder (`~/.local/share/orbit`, `~/.config/orbit`) for a reinstall.
`orbit uninstall --purge` (run as your user, before removing the package) deletes them and stops the service; or
delete the two folders yourself. Files other devices sent you stay in `~/Downloads/Orbit`. If you turned on the
uinput rule, delete it as shown above.

## Troubleshooting

**Logs.** `journalctl --user -u orbit -f`, and `~/.local/share/orbit/orbit.log` (`crash.log` beside it after a
crash). Run it in a terminal with `orbit --headless` to see the log live (stop the service first:
`systemctl --user stop orbit`).

**The service doesn't start.** `systemctl --user status orbit`. It belongs to the graphical session: it starts after
you log in to the desktop, not over SSH alone.

**Other devices can't reach this PC.** Check `tailscale status` shows them; check ufw (`sudo ufw status`, step 4);
make sure Orbit runs (`systemctl --user is-active orbit`). From another device, `curl http://<this PC's tailscale
IP>:17800/` should answer.

**No tray icon.** On GNOME install and enable `gnome-shell-extension-appindicator` ("AppIndicator and
KStatusNotifierItem Support"), then log out and in. Orbit runs without it; open the dashboard from the app menu.

**Clipboard sync doesn't work.** Install `wl-clipboard` and `xclip`. On GNOME under Wayland Orbit reads the
clipboard through XWayland (`xclip`), because GNOME doesn't let background apps watch the Wayland clipboard.
Copied images (PROTOCOL 41) go as `image/png` and need `xclip` or `wl-clipboard`; `xsel` handles text only.

**Screen view shows nothing, or the portal dialog never appears.** Install `xdg-desktop-portal` and your desktop's
backend (`xdg-desktop-portal-gnome` or `-kde`) and `gstreamer1.0-pipewire`, then log out and in. Delete
`~/.local/share/orbit/screen-portal.json` if you denied the dialog once. On X11 install `ffmpeg` and `xdotool`.

**Remote typing types the wrong characters.** Through uinput (step 6) Orbit can only send US-layout keys. The
RemoteDesktop portal doesn't have that limit.

**Volume or output switching does nothing.** Orbit uses `wpctl` (PipeWire) or `pactl` (PulseAudio); install
`wireplumber` or `pulseaudio-utils`.

**Power saver is missing.** It needs `power-profiles-daemon`. Hibernate shows only when logind says the PC can
hibernate (Ubuntu disables it by default).

**Pairings for other PCs are lost after a reboot, or Orbit warns about the keyring.** Orbit keeps its secret key in
your login keyring (GNOME Keyring or KWallet). Without one it uses `~/.local/share/orbit/secret.key`, protected only
by file permissions.
