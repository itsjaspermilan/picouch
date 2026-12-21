import { mount } from 'svelte'
import './theme.css'
import App from './App.svelte'

// The UI is designed for a 1920×1080 canvas; scale it to the actual screen (720p, 4K, …).
function fitToScreen() {
  document.documentElement.style.zoom = String(Math.min(innerWidth / 1920, innerHeight / 1080))
}
fitToScreen()
addEventListener('resize', fitToScreen)

export default mount(App, { target: document.getElementById('app')! })
