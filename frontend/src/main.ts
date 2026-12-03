import {createApp} from 'vue'
import App from './App.vue'
import './style.css'
import {isBenignUnhandledRejection, reportGlobalUIError} from './utils/diagnostics'

const app = createApp(App)

app.config.errorHandler = (err, _instance, info) => {
  console.error('[Saken Uninstaller UI]', info, err)
  reportGlobalUIError(err, info || 'vue-render')
}

if (typeof window !== 'undefined') {
  window.addEventListener('error', (event) => {
    const err = event.error ?? event.message
    reportGlobalUIError(err, event.filename ? `window:${event.filename}` : 'window:error')
  })

  window.addEventListener('unhandledrejection', (event) => {
    if (isBenignUnhandledRejection(event.reason)) {
      return
    }
    reportGlobalUIError(event.reason, 'promise:unhandledrejection')
  })
}

app.mount('#app')
