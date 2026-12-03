// SPDX-License-Identifier: GPL-3.0-or-later
// Orbit dashboard entry: styles, the app shell, then the session bootstrap (launch token → cookie, lock screen).
import { mount } from 'svelte';
import './app.css';
import App from './App.svelte';
import { bootSession } from './lib/session.svelte';

mount(App, { target: document.getElementById('app')! });
bootSession();
