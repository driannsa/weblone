// Load test (revision plan §4.7) — k6 script.
//
// Run against STAGING only, never production:
//   k6 run -e BASE=http://localhost:8078 -e SERIES_ID=<id> -e CHAPTER_ID=<id> scripts/loadtest.js
//
// Mix per the plan: 100 concurrent series reads, 50 chapter
// reads, 200 image fetches, 20 cold searches. Thresholds encode
// the documented capacity envelope; a breach fails the run.
import http from 'k6/http'
import { check } from 'k6'

const BASE = __ENV.BASE || 'http://localhost:8078'
const SERIES_ID = __ENV.SERIES_ID || ''
const CHAPTER_ID = __ENV.CHAPTER_ID || ''
const IMG_URL = __ENV.IMG_URL || ''

export const options = {
  scenarios: {
    series_reads: {
      executor: 'constant-vus', vus: 100, duration: '30s',
      exec: 'seriesReads', startTime: '0s',
    },
    chapter_reads: {
      executor: 'constant-vus', vus: 50, duration: '30s',
      exec: 'chapterReads', startTime: '5s',
    },
    image_fetches: {
      executor: 'constant-vus', vus: 200, duration: '30s',
      exec: 'imageFetches', startTime: '10s',
    },
    cold_search: {
      executor: 'constant-vus', vus: 20, duration: '30s',
      exec: 'coldSearch', startTime: '15s',
    },
  },
  thresholds: {
    http_req_failed: ['rate<0.01'],
    'http_req_duration{scenario:series_reads}': ['p(95)<1000'],
    'http_req_duration{scenario:chapter_reads}': ['p(95)<1000'],
    'http_req_duration{scenario:cold_search}': ['p(95)<1500'],
  },
}

export function seriesReads() {
  if (!SERIES_ID) return
  const r = http.get(`${BASE}/api/series/${SERIES_ID}`)
  check(r, { 'series 200': res => res.status === 200 })
}

export function chapterReads() {
  if (!CHAPTER_ID) return
  const r = http.get(`${BASE}/api/chapter/${CHAPTER_ID}`)
  check(r, { 'chapter 200': res => res.status === 200 })
}

export function imageFetches() {
  if (!IMG_URL) return
  const r = http.get(`${BASE}/img?u=${encodeURIComponent(IMG_URL)}&w=360`)
  check(r, { 'img 200': res => res.status === 200 })
}

export function coldSearch() {
  const q = `loadtest-${Math.floor(Math.random() * 1e6)}`
  const r = http.get(`${BASE}/api/search?q=${encodeURIComponent(q)}`)
  check(r, { 'search 200': res => res.status === 200 })
}
