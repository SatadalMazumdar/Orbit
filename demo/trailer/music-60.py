"""Synthesizes the 60 s "Orbit in 60 s" soundtrack (music-60.wav), extending music-lite.py: pad + arpeggio + light drums at
120 bpm from 4.4 s to the end card, a logo chord, fade-out, and sound effects read from sfx-60.json (written by
`bun render.mjs 60` from scenes-60.js: taps, chimes, whooshes, the phone ringing). numpy only."""
import json
import wave
from pathlib import Path

import numpy as np

SR = 44100
DUR = 60.0
N = int(SR * DUR)
BEAT = 0.5  # 120 bpm
rng = np.random.default_rng(7)
L = np.zeros(N)
R = np.zeros(N)


def t_axis(n):
    return np.arange(n) / SR


def add(sig, at, gain=1.0, pan=0.0):
    i = int(at * SR)
    if i >= N:
        return
    sig = sig[: N - i]
    L[i:i + len(sig)] += sig * gain * (1 - max(pan, 0))
    R[i:i + len(sig)] += sig * gain * (1 + min(pan, 0))


def lowpass(x, cutoff):
    """FFT brick-ish low-pass with a soft knee."""
    X = np.fft.rfft(x)
    f = np.fft.rfftfreq(len(x), 1 / SR)
    X *= 1 / (1 + (f / cutoff) ** 4)
    return np.fft.irfft(X, len(x))


def bandpass(x, lo, hi):
    X = np.fft.rfft(x)
    f = np.fft.rfftfreq(len(x), 1 / SR)
    X *= (1 / (1 + (lo / np.maximum(f, 1)) ** 4)) * (1 / (1 + (f / hi) ** 4))
    return np.fft.irfft(X, len(x))


def env(n, a, r, sustain=True):
    t = t_axis(n)
    e = np.minimum(1, t / max(a, 1e-4))
    tail = np.clip((n / SR - t) / max(r, 1e-4), 0, 1)
    return e * tail


def midi(m):
    return 440 * 2 ** ((m - 69) / 12)


CHORDS = [[57, 60, 64], [53, 57, 60], [48, 52, 55], [55, 59, 62]]
ROOTS = [45, 41, 48, 43]


def chord_at(t):
    return int(t // 2) % 4


def pluck(m, n=0.6, decay=7):
    t = t_axis(int(SR * n))
    f = midi(m)
    s = (np.sin(2 * np.pi * f * t) + 0.35 * np.sin(4 * np.pi * f * t)) * np.exp(-t * decay)
    return s * np.minimum(1, t / 0.004)


def tap():
    n = int(SR * 0.07)
    t = t_axis(n)
    return (np.sin(2 * np.pi * 1700 * t) * 0.6 + bandpass(rng.standard_normal(n), 2000, 9000)) * np.exp(-t * 70)


def chime(at, gain=0.05):
    for j, m in enumerate([76, 83]):
        t = t_axis(int(SR * 0.5))
        add(np.sin(2 * np.pi * midi(m) * t) * np.exp(-t * 8), at + j * 0.07, gain)


def whoosh(at, dur=0.55, gain=0.08):
    n = int(SR * dur)
    t = t_axis(n)
    add(bandpass(rng.standard_normal(n), 400, 5000) * np.sin(np.pi * t / dur) ** 2, at - dur / 2, gain, pan=-0.3)


# pad all along (soft in the intro)
for bar in range(int(DUR // 2)):
    t0 = bar * 2.0
    n = int(SR * 2.6)
    t = t_axis(n)
    s = np.zeros(n)
    for m in CHORDS[bar % 4]:
        for det in (-0.08, 0.0, 0.07):
            f = midi(m + 12) * 2 ** (det / 12)
            for h in range(1, 5):
                s += np.sin(2 * np.pi * f * h * t + h) / h ** 1.3
    s = lowpass(s, 800 if t0 < 4 else 1100) * env(n, 0.5, 0.9)
    add(s, t0, 0.018 if t0 < 4 else 0.022)

BEAT_A, BEAT_B = 4.5, 55.3
for k in range(int(DUR / BEAT)):
    tb = k * BEAT
    if BEAT_A <= tb < BEAT_B:
        t = t_axis(int(SR * 0.3))
        add(np.sin(2 * np.pi * np.cumsum(45 + 80 * np.exp(-t * 30)) / SR) * np.exp(-t * 10), tb, 0.26)
        t = t_axis(int(SR * 0.45))
        add(np.sin(2 * np.pi * midi(ROOTS[chord_at(tb)] - 12) * t) * np.exp(-t * 5), tb, 0.14)
        n = int(SR * 0.05)
        add(bandpass(rng.standard_normal(n), 6000, 14000) * np.exp(-t_axis(n) * 60), tb + BEAT / 2, 0.03, pan=0.2)
pattern = [0, 1, 2, 1]
for k in range(int(DUR / BEAT)):
    tb = k * BEAT
    if BEAT_A <= tb < BEAT_B:
        add(pluck(CHORDS[chord_at(tb)][pattern[k % 4]] + 24), tb, 0.026, pan=0.3 if k % 2 else -0.3)

cues = json.loads(Path(__file__).with_name("sfx-60.json").read_text())
for kind, at in cues:
    if kind == "tap":
        add(tap(), at, 0.12)
    elif kind == "chime":
        chime(at, 0.045)
    elif kind == "whoosh":
        whoosh(at, 0.6, 0.07)
    elif kind == "ring":
        for k in range(5):
            t = t_axis(int(SR * 0.14))
            add(np.sin(2 * np.pi * (1320 if k % 2 else 988) * t) * env(len(t), 0.005, 0.05), at + k * 0.34, 0.055, pan=0.4)
    elif kind == "pop":
        t = t_axis(int(SR * 0.4))
        add(np.sin(2 * np.pi * np.cumsum(220 + 500 * np.exp(-t * 18)) / SR) * np.exp(-t * 9), at, 0.16)
    elif kind == "hit":
        whoosh(at, 0.9, 0.08)
    elif kind == "logo":
        n = int(SR * 4.4)
        t = t_axis(n)
        s = np.zeros(n)
        for m in [45, 57, 60, 64, 69]:
            s += np.sin(2 * np.pi * midi(m) * t) + 0.3 * np.sin(4 * np.pi * midi(m) * t)
        add(lowpass(s, 2200) * env(n, 0.02, 3.6) * np.exp(-t * 0.3), at, 0.07)
        chime(at + 0.05, 0.06)

fade = np.ones(N)
f0 = int(58.4 * SR)
fade[f0:] = np.linspace(1, 0, N - f0) ** 1.5
fade[: int(0.08 * SR)] *= np.linspace(0, 1, int(0.08 * SR))
L *= fade
R *= fade
peak = max(np.abs(L).max(), np.abs(R).max())
L, R = L / peak * 0.89, R / peak * 0.89
L, R = np.tanh(L * 1.2) / np.tanh(1.2), np.tanh(R * 1.2) / np.tanh(1.2)
data = (np.stack([L, R], axis=1) * 32767).astype("<i2")
out = Path(__file__).with_name("music-60.wav")
with wave.open(str(out), "wb") as w:
    w.setnchannels(2)
    w.setsampwidth(2)
    w.setframerate(SR)
    w.writeframes(data.tobytes())
print("wrote", out)
