import { createRouter, createWebHashHistory } from 'vue-router'
import Home from './views/Home.vue'

// Perf plan P1.9: route-level code splitting. Home stays eager
// (it is the landing view); every other view loads on first
// navigation so the initial bundle only carries the shell + Home.
const Browse = () => import('./views/Browse.vue')
const Library = () => import('./views/Library.vue')
const Series = () => import('./views/Series.vue')
const Reader = () => import('./views/Reader.vue')
const Matches = () => import('./views/Matches.vue')
const Advanced = () => import('./views/Advanced.vue')

export default createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', name: 'home', component: Home },
    { path: '/hot/:sort', name: 'hot', component: Home },
    { path: '/browse', name: 'browse', component: Browse },
    { path: '/library', name: 'library', component: Library },
    { path: '/matches', name: 'matches', component: Matches },
    { path: '/advanced', name: 'advanced', component: Advanced },
    { path: '/search/:q', redirect: to => ({ path: '/browse', query: { text: to.params.q } }) },
    { path: '/series/:id', name: 'series', component: Series, props: true },
    { path: '/chapter/:id', name: 'chapter', component: Reader, props: true },
  ],
  scrollBehavior() { return { top: 0 } },
})
