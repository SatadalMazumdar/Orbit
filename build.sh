#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# One entry point for every Orbit build. `./build.sh help` lists the targets.
#
# `./build.sh release` (also the default with no target) builds everything into dist/: Orbit.exe (+ arm64),
# Orbit-mac.zip + Orbit.dmg, Orbit-phone.apk and SHA256SUMS; with the Orbit Teams module, also the extension
# (Orbit-Teams.exe, Orbit-Teams-arm64.exe, orbit-teams-mac, each with its .sig). Optional Authenticode signing of the
# exes: see agent/build.sh (ORBIT_SIGN_CERT/ORBIT_SIGN_PASS). Orbit doesn't update itself: users install each new
# version from the release page (or the Microsoft Store / Google Play). The iPhone app (ios/) builds on a Mac or in
# GitHub Actions (.github/workflows/apple.yml), never in `release`.
set -euo pipefail
cd "$(dirname "$0")"
export VERSION="${VERSION:-2.0.0}"
export ORBIT_URL="${ORBIT_URL:-https://github.com/pyANSH/Orbit}"
GO="${GO:-$(command -v go || echo "$HOME/.local/go/bin/go")}"

usage() {
  cat <<'USAGE'
usage: ./build.sh [target] [--sign] [--skip-tests]

targets (output in dist/):
  mac        Orbit.app for macOS: dist/Orbit-mac.zip + dist/Orbit.dmg (universal arm64 + Intel).
             Builds on macOS, Linux or WSL. Unsigned unless --sign.
  ios        Orbit for iPhone: dist/Orbit-iOS.ipa. Needs a Mac with Xcode. Unsigned unless --sign.
  ios-sim    Orbit for the iOS Simulator: dist/Orbit-iOS-simulator.zip. Needs a Mac with Xcode.
  windows    Orbit.exe + Orbit-arm64.exe (and the Mac zip/dmg, which build alongside). Linux/WSL/macOS.
  windows-store
             Microsoft Store packages: dist/Orbit-<version>-x64.msix, -arm64.msix and Orbit-<version>.msixbundle,
             unsigned (the Store signs them). Built with -tags store: no self-installer.
             Needs makeappx (Windows SDK; from WSL the Windows one is used). Partner Center identity from
             ORBIT_MSIX_IDENTITY, ORBIT_MSIX_PUBLISHER, ORBIT_MSIX_PUBLISHER_NAME (docs/WINDOWS-STORE.md).
  android    Orbit-phone.apk, the GitHub build. Needs the Android SDK / Android Studio.
  android-play
             Orbit-phone-play.aab, the Google Play bundle. Never part of `release`.
  linux      orbit_<version>_amd64.deb + orbit_<version>_arm64.deb for Ubuntu 22.04/24.04, and
             dist/SHA256SUMS-linux (packaging/linux/README.md). Linux/WSL; needs dpkg-deb. Not in release yet.
  release    (default) everything above except windows-store, android-play, iOS and linux, plus the signed
             update manifest and SHA256SUMS.
  help       this text

options:
  --sign        sign the build. mac: Developer ID + notarization on a Mac (ORBIT_MAC_IDENTITY,
                ORBIT_NOTARY_PROFILE; see agent/mac/sign.sh). ios: ORBIT_IOS_TEAM_ID (see ios/build.sh).
                Without --sign nothing asks for a certificate or key.
  --skip-tests  skip the unit tests (ios runs them by default; other targets don't run tests).

  VERSION=4.3.0 ./build.sh mac      sets the version (default 2.0.0).

  Android release signing comes from the environment (ORBIT_KEYSTORE, ORBIT_KEYSTORE_PASSWORD, ORBIT_KEY_ALIAS,
  ORBIT_KEY_PASSWORD; ORBIT_PLAY_* for a separate Play upload key), Gradle properties or
  ~/.orbit-signing/keystore.properties (android/app/build.gradle.kts). Without a key, `android` and `android-play`
  build unsigned (dist/Orbit-phone-unsigned.apk; the .aab unsigned) and `release` stops.
USAGE
}

target="" sign=0 skip_tests=0
for a in "$@"; do
  case "$a" in
    --sign) sign=1 ;;
    --skip-tests | --no-tests) skip_tests=1 ;;
    -h | --help | help) usage; exit 0 ;;
    mac | ios | ios-sim | windows | windows-store | android | android-play | linux | release) target="$a" ;;
    *) echo "unknown argument: $a" >&2; usage >&2; exit 2 ;;
  esac
done
target="${target:-release}"
mkdir -p dist

build_mac() {
  GO="$GO" ./agent/mac/build.sh dist
  if [ $sign = 1 ]; then
    [ "$(uname -s)" = Darwin ] || { echo "--sign for mac runs on a Mac (codesign + notarytool)" >&2; exit 1; }
    ./agent/mac/sign.sh dist/Orbit-mac.zip
  fi
  ls -lh dist/Orbit-mac.zip dist/Orbit.dmg
}

build_ios() {
  local args=("$1")
  [ $skip_tests = 1 ] && args+=(--skip-tests)
  if [ $sign = 1 ] && [ -z "${ORBIT_IOS_TEAM_ID:-}" ]; then
    echo "--sign for ios needs ORBIT_IOS_TEAM_ID (your Apple Developer team id); see ios/build.sh --help" >&2
    exit 1
  fi
  [ $sign = 1 ] || unset ORBIT_IOS_TEAM_ID
  ./ios/build.sh "${args[@]}" -o dist
}

# Dashboard (Svelte, agent/web/ui) into agent/web/static, which is committed: without Node the last build is used.
# agent/build.sh does the same for Windows/Mac.
build_dashboard() {
  if command -v npm >/dev/null; then
    (cd agent/web/ui && npm ci --silent --no-audit --no-fund && npm run build --silent)
  else
    echo "npm not found: using the committed dashboard in agent/web/static"
  fi
}

# Debian packages (packaging/linux/build-deb.sh), plus AppImages when appimagetool is at hand (APPIMAGETOOL or on
# PATH; packaging/linux/appimage/build-appimage.sh).
build_linux() {
  build_dashboard
  local v="${VERSION//-/\~}" # the Debian version (build-deb.sh)
  local files=("orbit_${v}_amd64.deb" "orbit_${v}_arm64.deb")
  export GO="$GO"
  ./packaging/linux/build-deb.sh dist amd64 arm64
  rm -f "dist/Orbit-$VERSION-x86_64.AppImage" "dist/Orbit-$VERSION-aarch64.AppImage"
  if [ -n "${APPIMAGETOOL:-}" ] || command -v appimagetool >/dev/null; then
    ./packaging/linux/appimage/build-appimage.sh dist amd64 arm64
    files+=("Orbit-$VERSION-x86_64.AppImage" "Orbit-$VERSION-aarch64.AppImage")
  else
    echo "AppImage: skipped (set APPIMAGETOOL; see packaging/linux/README.md)"
  fi
  (cd dist && sha256sum "${files[@]}" >SHA256SUMS-linux)
  (cd dist && ls -lh "${files[@]}")
  cat dist/SHA256SUMS-linux
}

build_android() {
  # Orbit Teams engine for the phone (gomobile → android/teams-core/teams-core.aar). Before teams/mobile exists the
  # phone app builds without it (Teams then runs its demo engine).
  if [ -d teams/mobile ]; then GO="$GO" ./android/teams-core/build.sh; else echo "teams/mobile missing: phone app without the Teams engine"; fi
  (cd android && ./gradlew -q -PorbitVersion="$VERSION" :app:assembleGithubRelease)
  local out=android/app/build/outputs/apk/github/release
  rm -f dist/Orbit-phone-unsigned.apk
  if [ -f "$out/app-github-release.apk" ]; then
    cp "$out/app-github-release.apk" dist/Orbit-phone.apk
    ls -lh dist/Orbit-phone.apk
  elif [ "$target" = release ]; then
    echo "no Android release key: set ORBIT_KEYSTORE… or ~/.orbit-signing/keystore.properties (./build.sh help)" >&2
    exit 1
  else
    cp "$out/app-github-release-unsigned.apk" dist/Orbit-phone-unsigned.apk
    echo "unsigned (no release key): sign it before installing or publishing" >&2
    ls -lh dist/Orbit-phone-unsigned.apk
  fi
}

# Google Play bundle: the play flavor. Play re-signs it with the app
# signing key; the upload key comes from ORBIT_PLAY_* (or the GitHub key). Unsigned without a key.
build_android_play() {
  if [ -d teams/mobile ]; then GO="$GO" ./android/teams-core/build.sh; else echo "teams/mobile missing: phone app without the Teams engine"; fi
  (cd android && ./gradlew -q -PorbitVersion="$VERSION" :app:bundlePlayRelease)
  cp android/app/build/outputs/bundle/playRelease/app-play-release.aab dist/Orbit-phone-play.aab
  ls -lh dist/Orbit-phone-play.aab
}

case "$target" in
  mac) build_mac; exit 0 ;;
  ios) build_ios ipa; exit 0 ;;
  ios-sim) build_ios sim; exit 0 ;;
  windows) ./agent/build.sh; exit 0 ;;
  windows-store) GO="$GO" ./packaging/windows/msix/build.sh dist; exit 0 ;;
  android) build_android; exit 0 ;;
  linux) build_linux; exit 0 ;;
  android-play) build_android_play; exit 0 ;;
esac

# release (Windows, Mac, Android; the Linux packages build with `./build.sh linux` and can join here later, with their
# files added to SHA256SUMS)
./agent/build.sh
build_android
rm -f dist/Orbit-watch.apk # the Wear OS app was dropped (docs/REDESIGN.md 9)
# Published hashes of everything in the release (docs/TRANSPARENCY.md: how to verify a download).
(cd dist && sha256sum Orbit.exe Orbit-arm64.exe Orbit-mac.zip Orbit.dmg Orbit-phone.apk \
  $(ls Orbit-Teams.exe Orbit-Teams-arm64.exe orbit-teams-mac Orbit-Teams.exe.sig Orbit-Teams-arm64.exe.sig orbit-teams-mac.sig \
     Orbit-Teams-Funnel.exe Orbit-Teams-Funnel-arm64.exe Orbit-Teams-Funnel.exe.sig Orbit-Teams-Funnel-arm64.exe.sig 2>/dev/null) >SHA256SUMS)
ls -lh dist
cat dist/SHA256SUMS
