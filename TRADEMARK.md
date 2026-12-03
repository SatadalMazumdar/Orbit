# Orbit name and official releases

Orbit's source code is free software under the **GNU General Public License v3.0 or later** ([LICENSE](LICENSE)). You
may use, study, change and share it under that license.

The license covers the code. It does **not** cover:

- **The name "Orbit"** as the name of this app, together with its logo and icons in `design/` and `agent/assets/`
  when they identify the official app.
- **Official signed releases**: the builds published on this repository's GitHub Releases page and in the official
  store listings (Microsoft Store, Google Play), signed with the maintainer's keys: the Android app
  signing key and the Apple / Microsoft signing identities.

These belong to the maintainer of the official Orbit repository.

## What this means for forks

You're welcome to fork Orbit. If you **distribute** a modified version (a download, a store listing, a package in a
repository):

1. **Use a different name** and your own logo, so nobody mistakes your build for the official Orbit. "Based on
   Orbit" or "a fork of Orbit" in your description is fine and appreciated.
2. **Sign it with your own keys.** Generate your own keystore and signing identities
   ([CONTRIBUTING.md → Signing your own builds](CONTRIBUTING.md#signing-your-own-builds)), so your builds are never
   mistaken for official ones. Android only installs an APK over an app signed with the same key, so a fork can't
   replace the official Android app, and the official app can't replace yours. That separation is intentional.
3. **Change the identifiers** that would collide with the official app: the Android `applicationId` (`dev.orbit`),
   the Windows package identity and AppUserModelID, the macOS/iOS bundle identifiers, and the project URL
   (`ORBIT_URL`).
4. Keep the GPL obligations: ship the license, give your users the source of your version, and keep the existing
   copyright and license notices.

## What you can do without asking

- Build Orbit from source for yourself, your family or your organisation, with or without changes, and call it
  Orbit while it isn't redistributed.
- Write about Orbit, link to it, review it, make videos and tutorials, and use the name to refer to the official
  project ("works with Orbit", "made for Orbit").
- Package the **unmodified** official source for a Linux distribution under the Orbit name, as long as the package
  says it's a community build (not signed by the maintainer) and the name isn't used for a modified version.

If you're unsure, open an issue and ask.
