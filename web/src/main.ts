import './style.css'
import { app } from './app'

// Initialize Alpine.js data
declare global {
  interface Window {
    app: typeof app;
  }
}

window.app = app;
