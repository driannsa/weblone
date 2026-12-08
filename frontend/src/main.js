import { createApp } from 'vue'
import { initVitals } from './vitals.js'
import App from './App.vue'
import router from './router.js'
import './assets/style.css'

createApp(App).use(router).mount('#app')
initVitals()
