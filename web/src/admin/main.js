import '../lib/app.css'
import { browserTheme } from '../lib/theme.js'

browserTheme()?.apply() // before anything is drawn, so a chosen scheme does not flash
import { mount } from 'svelte'
import Admin from './Admin.svelte'
mount(Admin, { target: document.getElementById('app') })
