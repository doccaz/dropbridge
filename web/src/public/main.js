import '../lib/app.css'
import { browserTheme } from '../lib/theme.js'
import { initLang } from '../lib/i18n.svelte.js'

browserTheme()?.apply() // before anything is drawn, so a chosen scheme does not flash
initLang() // likewise the language: no flash of English
import { mount } from 'svelte'
import Public from './Public.svelte'
mount(Public, { target: document.getElementById('app') })
