import { createRouter, createWebHashHistory } from 'vue-router'
import Home from './views/Home.vue'
import Browse from './views/Browse.vue'
import Library from './views/Library.vue'
import Series from './views/Series.vue'
import Reader from './views/Reader.vue'
import Matches from './views/Matches.vue'

export default createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', name: 'home', component: Home },
    { path: '/hot/:sort', name: 'hot', component: Home },
    { path: '/browse', name: 'browse', component: Browse },
    { path: '/library', name: 'library', component: Library },
    { path: '/matches', name: 'matches', component: Matches },
    { path: '/search/:q', redirect: to => ({ path: '/browse', query: { text: to.params.q } }) },
    { path: '/series/:id', name: 'series', component: Series, props: true },
    { path: '/chapter/:id', name: 'chapter', component: Reader, props: true },
  ],
  scrollBehavior() { return { top: 0 } },
})
