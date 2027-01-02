import '@fontsource/barlow/latin-400.css'
import '@fontsource/barlow/latin-500.css'
import '@fontsource/barlow/latin-600.css'
import '@fontsource/barlow/latin-ext-400.css'
import '@fontsource/barlow/latin-ext-500.css'
import '@fontsource/barlow/latin-ext-600.css'
import '@fontsource/barlow/vietnamese-400.css'
import '@fontsource/barlow/vietnamese-500.css'
import '@fontsource/barlow/vietnamese-600.css'
import './styles/themes.css'
import './styles/base.css'
import './styles/controls.css'
import './styles/pages.css'
import './styles/edge.css'
import './styles/records.css'
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app'
import { auto, change, resolve } from './lib/lang'
import { PreferencesProvider } from './preferences'
import { AppProvider } from './state'

const render = () =>
  createRoot(document.getElementById('root')!).render(
    <StrictMode>
      <AppProvider>
        <PreferencesProvider>
          <App />
        </PreferencesProvider>
      </AppProvider>
    </StrictMode>,
  )

// 先拿到翻譯再畫，不然會閃一下中文。拿不到也要看得到畫面
change(resolve(document.documentElement.dataset.lang ?? auto)).then(render, render)
