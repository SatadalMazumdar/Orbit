// SPDX-License-Identifier: GPL-3.0-or-later
/// <reference types="vitest/config" />
// Orbit dashboard build. Output goes to ../static, which agent/web/embed.go embeds into Orbit.exe, so `go build`
// never needs Node. `npm run dev` serves the UI with a mock agent (mock/demo.ts) for design work.
import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';
import { orbitMock } from './mock/plugin.ts';

export default defineConfig(({ command }) => ({
  base: '/',
  plugins: [svelte(), command === 'serve' && !process.env.VITEST ? orbitMock() : null],
  build: {
    outDir: '../static',
    emptyOutDir: true,
    target: 'chrome120', // WebView2 is evergreen Chromium
    modulePreload: { polyfill: false }, // the CSP allows no inline script; Chromium needs no polyfill
    assetsInlineLimit: 0, // no data: fonts/images (CSP font-src 'self')
    reportCompressedSize: true,
    rolldownOptions: {
      output: {
        // go:embed skips names starting with "_" or ".": keep every emitted name plain
        entryFileNames: 'assets/app-[hash].js',
        chunkFileNames: 'assets/c-[hash].js',
        assetFileNames: 'assets/a-[hash][extname]',
      },
    },
  },
  test: { include: ['test/**/*.test.ts'], environment: 'node' },
}));
