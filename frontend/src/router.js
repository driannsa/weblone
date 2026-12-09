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
const Legal = () => import('./views/Legal.vue')

export default createRouter({
  history: createWebHashHistory(),
  routes: [
    { path: '/', name: 'home', component: Home },
    { path: '/hot/:sort', name: 'hot', component: Home },
    { path: '/browse', name: 'browse', component: Browse },
    { path: '/library', name: 'library', component: Library },
    { path: '/matches', name: 'matches', component: Matches },
    { path: '/advanced', name: 'advanced', component: Advanced },
    { path: '/privacy', name: 'privacy', component: Legal, props: { page: 'privacy' } },
    { path: '/terms', name: 'terms', component: Legal, props: { page: 'terms' } },
    { path: '/search/:q', redirect: (to) => ({ path: '/browse', query: { text: to.params.q } }) },
    { path: '/series/:id', name: 'series', component: Series, props: true },
    { path: '/chapter/:id', name: 'chapter', component: Reader, props: true },
  ],
  // Query-only navigations — same route name AND same params,
  // only the query differs (browse filter replaces, the MAL
  // return param strip, ?p= page-follow writes) — must never
  // scroll: they happen in place, mid-reading or mid-filtering,
  // and a scroll reset there reads as a yank to the top. Real
  // navigations (including chapter → chapter, where the params
  // change) still start at the top.
  scrollBehavior(to, from) {
    if (from.name && to.name === from.name && JSON.stringify(to.params) === JSON.stringify(from.params)) return false
    return { top: 0 }
  },
})
