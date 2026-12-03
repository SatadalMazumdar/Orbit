"""Synthesizes the 30 s "one place" cut soundtrack (music-lite.wav): pad + arpeggio + light drums at 120 bpm, a riser into the
"Remote screen" reveal, and sound effects synced to scenes.js (whooshes on scene changes, taps, the phone ringing,
typing). numpy only."""
import wave
from pathlib import Path

import numpy as np

SR = 44100
DUR = 30.0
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


# pad all along (soft until the hub appears)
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
    s = lowpass(s, 800 if t0 < 3 else 1100) * env(n, 0.5, 0.9)
    add(s, t0, 0.018 if t0 < 3 else 0.024)

# light beat from 5.5 s: kick on beats, hats off-beat, sparse arpeggio (silent during the 25–25.7 collapse)
for k in range(int(DUR / BEAT)):
    tb = k * BEAT
    if 5.5 <= tb < 25.0:
        t = t_axis(int(SR * 0.3))
        add(np.sin(2 * np.pi * np.cumsum(45 + 80 * np.exp(-t * 30)) / SR) * np.exp(-t * 10), tb, 0.3)
        t = t_axis(int(SR * 0.45))
        add(np.sin(2 * np.pi * midi(ROOTS[chord_at(tb)] - 12) * t) * np.exp(-t * 5), tb, 0.16)
        n = int(SR * 0.05)
        add(bandpass(rng.standard_normal(n), 6000, 14000) * np.exp(-t_axis(n) * 60), tb + BEAT / 2, 0.035, pan=0.2)
pattern = [0, 1, 2, 1]
for k in range(int(DUR / BEAT)):
    tb = k * BEAT
    if 5.5 <= tb < 25.0:
        add(pluck(CHORDS[chord_at(tb)][pattern[k % 4]] + 24), tb, 0.03, pan=0.3 if k % 2 else -0.3)

# hub pops in, devices gather
t = t_axis(int(SR * 0.4))
add(np.sin(2 * np.pi * np.cumsum(220 + 500 * np.exp(-t * 18)) / SR) * np.exp(-t * 9), 2.9, 0.18)
whoosh(3.2, 0.8, 0.1)

# beats: chip leaves the hub (tap), lands (chime)
for send, land in [(5.8, 6.6), (8.3, 9.0), (10.8, 11.3), (15.8, 16.95), (16.35, 16.95)]:
    add(tap(), send, 0.13)
    chime(land)
for k in range(5):  # phone ringing
    t = t_axis(int(SR * 0.14))
    add(np.sin(2 * np.pi * (1320 if k % 2 else 988) * t) * env(len(t), 0.005, 0.05), 11.3 + k * 0.34, 0.06, pan=0.4)
t = t_axis(int(SR * 1.2))  # check: a soft pulse swell
add(np.sin(2 * np.pi * midi(64) * t) * np.sin(np.pi * t / 1.2) ** 2, 13.3, 0.05)
for at in np.arange(18.4, 21.0, 0.32):  # control: soft clicks
    add(tap(), at, 0.05, pan=0.2)

# "All of it": quick ticks up the scale, earbuds ring
for i, at in enumerate([21.3, 21.65, 22.0, 22.3, 22.65, 23.0]):
    add(tap(), at, 0.1)
    add(pluck(CHORDS[0][i % 3] + 24 + 12 * (i // 3), 0.4, 9), at + 0.05, 0.04)
for k in range(3):
    t = t_axis(int(SR * 0.12))
    add(np.sin(2 * np.pi * 1568 * t) * env(len(t), 0.005, 0.04), 22.6 + k * 0.33, 0.05, pan=-0.4)

# collapse and the logo chord
whoosh(25.2, 0.7, 0.1)
n = int(SR * 4.2)
t = t_axis(n)
s = np.zeros(n)
for m in [45, 57, 60, 64, 69]:
    s += np.sin(2 * np.pi * midi(m) * t) + 0.3 * np.sin(4 * np.pi * midi(m) * t)
add(lowpass(s, 2200) * env(n, 0.02, 3.5) * np.exp(-t * 0.3), 25.7, 0.07)
chime(25.75, 0.06)

fade = np.ones(N)
f0 = int(29.0 * SR)
fade[f0:] = np.linspace(1, 0, N - f0) ** 1.5
fade[: int(0.08 * SR)] *= np.linspace(0, 1, int(0.08 * SR))
L *= fade
R *= fade
peak = max(np.abs(L).max(), np.abs(R).max())
L, R = L / peak * 0.89, R / peak * 0.89
L, R = np.tanh(L * 1.2) / np.tanh(1.2), np.tanh(R * 1.2) / np.tanh(1.2)
data = (np.stack([L, R], axis=1) * 32767).astype("<i2")
out = Path(__file__).with_name("music-lite.wav")
with wave.open(str(out), "wb") as w:
    w.setnchannels(2)
    w.setsampwidth(2)
    w.setframerate(SR)
    w.writeframes(data.tobytes())
print("wrote", out)
