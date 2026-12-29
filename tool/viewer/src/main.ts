import { mount } from 'svelte';
import './fonts.css';
import './app.css';
import App from './App.svelte';
import { nav } from './lib/history.svelte';

nav.start();
mount(App, { target: document.getElementById('app')! });
