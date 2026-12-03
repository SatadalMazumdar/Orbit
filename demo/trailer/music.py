"""Synthesizes the trailer soundtrack (music.wav): pad + arpeggio + light drums at 120 bpm, a riser into the
"Remote screen" reveal, and sound effects synced to scenes.js (whooshes on scene changes, taps, the phone ringing,
typing). numpy only."""
import wave
from pathlib import Path

import numpy as np

SR = 44100
DUR = 56.0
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


# A minor · F · C · G, 2 s each (one bar of 4 beats)
CHORDS = [[57, 60, 64], [53, 57, 60], [48, 52, 55], [55, 59, 62]]
ROOTS = [45, 41, 48, 43]


def chord_at(t):
    return int(t // 2) % 4


# --- pad: detuned saw-ish voices, low-passed, whole track
for bar in range(int(DUR // 2)):
    t0 = bar * 2.0
    c = CHORDS[bar % 4]
    n = int(SR * 2.6)
    t = t_axis(n)
    s = np.zeros(n)
    for m in c:
        for det in (-0.08, 0.0, 0.07):
            f = midi(m + 12) * 2 ** (det / 12)
            for h in range(1, 6):
                s += np.sin(2 * np.pi * f * h * t + h) / h ** 1.3
    s = lowpass(s, 1400 if 35.4 <= t0 < 49 else 900) * env(n, 0.5, 0.9)
    level = 0.022 if t0 < 52 else 0.03
    add(s, t0, level, pan=0.0)

# --- sub bass on beats from 5.2 s
for k in range(int(DUR / BEAT)):
    tb = k * BEAT
    if tb < 5.0 or tb >= 52.6:
        continue
    root = ROOTS[chord_at(tb)]
    n = int(SR * 0.45)
    t = t_axis(n)
    s = np.sin(2 * np.pi * midi(root - 12) * t) * np.exp(-t * 5)
    add(s, tb, 0.22)

# --- pluck arpeggio (8ths) from 5.2 s, brighter in the hero section
pattern = [0, 1, 2, 1, 0, 2, 1, 2]
for k in range(int(DUR / (BEAT / 2))):
    tb = k * BEAT / 2
    if tb < 5.2 or tb >= 52.6:
        continue
    c = CHORDS[chord_at(tb)]
    m = c[pattern[k % 8]] + 24
    n = int(SR * 0.6)
    t = t_axis(n)
    f = midi(m)
    s = (np.sin(2 * np.pi * f * t) + 0.35 * np.sin(2 * np.pi * 2 * f * t) + 0.12 * np.sin(2 * np.pi * 3 * f * t)) * np.exp(-t * 7)
    s *= np.minimum(1, t / 0.004)
    gain = 0.05 if 35.4 <= tb < 49 else 0.035
    add(s, tb, gain, pan=0.35 if k % 2 else -0.35)

# --- drums: kick on beats, hats on off-beats, clap on 2 & 4 (hero only)
for k in range(int(DUR / BEAT)):
    tb = k * BEAT
    if 5.2 <= tb < 52.6 and not (33.4 <= tb < 35.4):
        n = int(SR * 0.35)
        t = t_axis(n)
        f = 45 + 90 * np.exp(-t * 30)
        s = np.sin(2 * np.pi * np.cumsum(f) / SR) * np.exp(-t * 9)
        add(s, tb, 0.42 if tb >= 12 else 0.28)
    if 12.2 <= tb < 52.6 and not (33.4 <= tb < 35.4):
        n = int(SR * 0.06)
        s = bandpass(rng.standard_normal(n), 6000, 14000) * np.exp(-t_axis(n) * 60)
        add(s, tb + BEAT / 2, 0.05, pan=0.2)
    if 35.4 <= tb < 49 and k % 2 == 1:
        n = int(SR * 0.2)
        s = bandpass(rng.standard_normal(n), 900, 4000) * np.exp(-t_axis(n) * 22)
        add(s, tb, 0.12)

# --- riser into the reveal (33.4 → 35.4) and an impact at 35.4
n = int(SR * 2.0)
t = t_axis(n)
noise = rng.standard_normal(n)
rise = np.zeros(n)
for i, seg in enumerate(np.array_split(np.arange(n), 20)):  # sweep the band upwards
    lo = 300 * 1.25 ** i
    rise[seg] = bandpass(noise, lo, lo * 3)[seg]
rise *= (t / 2.0) ** 2
add(rise, 33.4, 0.35)
n = int(SR * 1.6)
t = t_axis(n)
boom = np.sin(2 * np.pi * np.cumsum(38 + 60 * np.exp(-t * 8)) / SR) * np.exp(-t * 2.5)
add(boom, 35.4, 0.6)
add(lowpass(rng.standard_normal(n), 2500) * np.exp(-t * 4), 35.4, 0.12)

# --- whooshes on scene changes
for at in [5.2, 12.2, 18.2, 24.2, 30.2, 42.6, 49.0, 52.6]:
    n = int(SR * 0.55)
    t = t_axis(n)
    s = bandpass(rng.standard_normal(n), 400, 5000) * np.sin(np.pi * t / 0.55) ** 2
    add(s, at - 0.25, 0.09, pan=-0.3)

# --- taps (scene start + local time from scenes.js)
for at in [5.2 + 1.5, 5.2 + 5.6, 18.2 + 1.4, 30.2 + 3.45, 35.4 + 2.35, 35.4 + 4.9, 35.4 + 5.25, 42.6 + 0.9, 49.0 + 2.2]:
    n = int(SR * 0.08)
    t = t_axis(n)
    s = (np.sin(2 * np.pi * 1800 * t) * 0.6 + bandpass(rng.standard_normal(n), 2000, 9000)) * np.exp(-t * 70)
    add(s, at, 0.16)

# --- success chimes: laptop locked, undo cancelled, file saved, call answered
for at in [5.2 + 2.45, 5.2 + 5.75, 24.2 + 4.2, 30.2 + 3.55, 49.0 + 2.4]:
    for j, m in enumerate([76, 83]):
        n = int(SR * 0.5)
        t = t_axis(n)
        add(np.sin(2 * np.pi * midi(m) * t) * np.exp(-t * 8), at + j * 0.07, 0.05)

# --- the phone ringing (18.2 + 2.0 → 5.6)
for k in range(10):
    at = 18.2 + 2.0 + k * 0.34
    if at > 18.2 + 5.4:
        break
    n = int(SR * 0.15)
    t = t_axis(n)
    f = 1320 if k % 2 else 988
    add(np.sin(2 * np.pi * f * t) * env(n, 0.005, 0.05), at, 0.07, pan=0.4)

# --- typing ticks: palette (49.5–50.5), Wispr text (44.5–48)
for at in list(np.arange(49.5, 50.5, 0.06)) + list(np.arange(44.5, 47.9, 0.075)):
    n = int(SR * 0.025)
    t = t_axis(n)
    s = bandpass(rng.standard_normal(n), 2500, 8000) * np.exp(-t * 200)
    add(s, at + rng.uniform(-0.01, 0.01), 0.05, pan=0.3 if at > 49 else 0.4)

# --- final chord swell + fade
fade = np.ones(N)
f0 = int(54.6 * SR)
fade[f0:] = np.linspace(1, 0, N - f0) ** 1.5
fin = int(0.08 * SR)
fade[:fin] *= np.linspace(0, 1, fin)
L *= fade
R *= fade

peak = max(np.abs(L).max(), np.abs(R).max())
L, R = L / peak * 0.89, R / peak * 0.89
# gentle soft clip
L, R = np.tanh(L * 1.2) / np.tanh(1.2), np.tanh(R * 1.2) / np.tanh(1.2)
data = (np.stack([L, R], axis=1) * 32767).astype("<i2")
out = Path(__file__).with_name("music.wav")
with wave.open(str(out), "wb") as w:
    w.setnchannels(2)
    w.setsampwidth(2)
    w.setframerate(SR)
    w.writeframes(data.tobytes())
print("wrote", out)
