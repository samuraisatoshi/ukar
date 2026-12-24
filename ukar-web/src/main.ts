import './styles/index.css'
import { initTheme } from './theme'
import './components/kb-app-shell'
import './components/kb-login-dialog'

initTheme()

const app = document.getElementById('app')!
app.innerHTML = '<kb-app-shell></kb-app-shell><kb-login-dialog></kb-login-dialog>'
