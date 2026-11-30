import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './assets/main.css'
import App from './App'

async function iniciarApp() {
  const modoMocks = new URLSearchParams(window.location.search).get('mocks') === 'true'
  if (modoMocks) {
    const { setupWorker } = await import('msw/browser')
    const { handlers } = await import('./mocks/handlers')
    await setupWorker(...handlers).start({ onUnhandledRequest: 'bypass', quiet: true })
  }

  const rootEl = document.getElementById('root')
  if (rootEl) {
    createRoot(rootEl).render(
      <StrictMode>
        <App />
      </StrictMode>
    )
  }
}

void iniciarApp()
