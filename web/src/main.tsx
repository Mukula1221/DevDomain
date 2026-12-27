import '@fontsource/barlow/latin-400.css'
import '@fontsource/barlow/latin-500.css'
import '@fontsource/barlow/latin-600.css'
import './styles/themes.css'
import './styles/base.css'
import './styles/controls.css'
import './styles/pages.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app'
import { PreferencesProvider } from './preferences'
import { AppProvider } from './state'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <AppProvider>
      <PreferencesProvider>
        <App />
      </PreferencesProvider>
    </AppProvider>
  </StrictMode>,
)
