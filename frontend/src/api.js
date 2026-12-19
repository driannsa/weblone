// API client + image URL helpers.
import { store } from './store.js'

const QW = { low: 600, med: 900, high: 1200, orig: 0 }

async function fail(r) {
  let msg = `request failed: ${r.status}`
  try {
    const b = await r.json()
    if (b && b.error) msg = b.error
  } catch {
    /* keep the generic message */
  }
  const e = new Error(msg)
  e.status = r.status
  throw e
}

export async function api(path, opts) {
  const r = await fetch(path, opts)
  if (!r.ok) await fail(r)
  return r.json()
}

async function put(path, body) {
  const r = await fetch(path, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!r.ok) await fail(r)
  return r.json()
}
async function post(path) {
  const r = await fetch(path, { method: 'POST' })
  if (!r.ok) await fail(r)
  return r.json()
}
async function postBody(path, body) {
  const r = await fetch(path, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!r.ok) await fail(r)
  return r.json()
}

/** MyAnimeList sync (backend holds the OAuth tokens, per
 * account). Sync and catalog curation are login-gated: logging
 * in with MyAnimeList sets a session cookie that rides along on
 * these calls automatically, and each session only ever touches
 * its own account's link. (The short-lived wc_mal_key from the
 * key-gate design is cleaned up here; nothing reads it
 * anymore.) */
try {
  localStorage.removeItem('wc_mal_key')
} catch {
  /* ignore */
}
// Silent-merge A4: alternate upstream URLs for one page of a
// chapter (from its other variants), for silent in-reader swaps.
export const pageAlternates = (chapterId, n) => api(`/api/chapter/${chapterId}/page/${n}/alternates`)
// Advanced mode (silent-merge D5): merge internals, owner-gated.
export const advancedOverview = () => api('/api/advanced/overview')
export const seriesDebug = (id) => api(`/api/series/${id}/debug`)
export const resyncSeries = (id) => post(`/api/series/${id}/resync`)
export const runDiscoveryNow = () => post('/api/discovery/run')
export const malStatus = () => api('/api/mal/status')
export const malList = () => api('/api/mal/list')
export const malUpdate = (malId, fields) => postBody('/api/mal/update', { mal_id: malId, ...fields })
export const malResolve = (seriesIds, malIds) =>
  postBody('/api/mal/resolve', { series_ids: seriesIds, mal_ids: malIds })
export const malResolveTitles = (entries) => postBody('/api/mal/resolve-titles', { entries })
export const malUnlink = () => post('/api/mal/unlink')
export const malLogout = () => post('/api/mal/logout')

/** Merge controls (docs/MERGE-SOURCE-DESIGN.md §9–§10). */
export const setSourcePolicy = (seriesId, source, mode) =>
  put(`/api/series/${encodeURIComponent(seriesId)}/source-policy`, { source, mode })
export const setChapterChoice = (chapterId, variantId) =>
  put(`/api/chapters/${encodeURIComponent(chapterId)}/choice`, { variant_id: variantId || '' })
export const pendingMatches = () => api('/api/matches/pending')
export const acceptMatch = (id) => post(`/api/matches/${encodeURIComponent(id)}/accept`)
export const rejectMatch = (id) => post(`/api/matches/${encodeURIComponent(id)}/reject`)

/**
 * Library availability: chapter totals plus the compact chapter
 * list for a batch of series, the data behind the Library's
 * per-card captions. Chunked at 100 ids per call (the endpoint
 * caps at 200); ids the catalog has never seen are simply
 * absent from the returned map.
 */
export async function libraryAvailability(ids) {
  const out = {}
  for (let i = 0; i < ids.length; i += 100) {
    const chunk = ids.slice(i, i + 100)
    const part = await api(`/api/library-availability?ids=${chunk.map(encodeURIComponent).join(',')}`)
    Object.assign(out, part)
  }
  return out
}

export const hot = (sort = 'weekly_views') => api(`/api/hot?sort=${sort}`)
export const latest = (page = 1) => api(`/api/latest/${page}`)
// Perf plan P2.1 + live-search merge (2026-12-19): the search
// box asks the local index first (wait=db — instant, never
// touches an upstream) and paints that. A total DB miss refetches
// wait=all (all-source fan-out grows the index). Otherwise phase
// 2 asks wait=live (Atsumaru-only Typesense) and the caller
// appends genuinely new series to the shown list, so an
// Atsu-only series is not hidden behind a weaker local match.
export const quickSearch = (q, signal) =>
  api(`/api/search?wait=db&q=${encodeURIComponent(q)}`, { signal })
export const liveSearch = (q, signal) =>
  api(`/api/search?wait=live&q=${encodeURIComponent(q)}`, { signal })
export const fullSearch = (q, signal) =>
  api(`/api/search?q=${encodeURIComponent(q)}`, { signal })
export const genres = () => api('/api/genres')
// Perf plan P5.1: the series detail chapter list is paged
// server-side. page = {offset, limit<=500, order: 'asc'|'desc'};
// omitted, the server defaults to the first 100, newest first.
export const series = (id, page) => {
  let path = `/api/series/${encodeURIComponent(id)}`
  if (page) {
    const qs = new URLSearchParams()
    if (page.offset != null) qs.set('offset', page.offset)
    if (page.limit != null) qs.set('limit', page.limit)
    if (page.order) qs.set('order', page.order)
    path += `?${qs}`
  }
  return api(path)
}
export const seriesChapters = (id, { offset = 0, limit = 100, order = 'desc' } = {}) =>
  api(`/api/series/${encodeURIComponent(id)}/chapters?offset=${offset}&limit=${limit}&order=${order}`)
export const chapter = (id) => api(`/api/chapter/${encodeURIComponent(id)}`)

/**
 * Hover prefetch: when the user points at a series card or a chapter row we
 * warm that detail call (metadata + chapter list / page list) into a short
 * TTL promise cache, so the click that follows renders instantly instead of
 * waiting on the network. Views consume through seriesDetail/chapterDetail;
 * a prefetch that never gets clicked just expires. Mutations invalidate.
 */
const PREFETCH_TTL = 60_000
const seriesCache = new Map()
const chapterCache = new Map()

function warm(cache, id, load) {
  const hit = cache.get(id)
  if (hit && Date.now() - hit.t < PREFETCH_TTL) return hit.p
  const p = load(id).catch((e) => {
    cache.delete(id)
    throw e
  })
  cache.set(id, { p, t: Date.now() })
  // Perf plan P7: hover-prefetch caches are capped (LRU, 64
  // entries) so enthusiastic browsing cannot grow them forever.
  while (cache.size > 64) cache.delete(cache.keys().next().value)
  return p
}

// The exact first page Series.vue loads, so prefetch warms the
// cache key the click actually consumes (unpaged warming never
// hit the paged key).
function firstDetailPage() {
  let order = 'desc'
  try {
    if (localStorage.getItem('wc_chap_order') === 'asc') order = 'asc'
  } catch { /* private mode */ }
  return { offset: 0, limit: store.chapPerPage || 50, order }
}

export function prefetchSeries(id) {
  if (!id) return
  const p = seriesDetail(id, firstDetailPage())
  // also warm the cover at the size the series header uses, plus the
  // "You may also like" computation, so the whole page paints at once
  p.then((d) => {
    if (d && d.cover) {
      const im = new Image()
      im.src = px(d.cover, 420)
    }
    if (d) similar(d).catch(() => {})
  }).catch(() => {})
}
export function seriesDetail(id, page) {
  const key = page ? `${id}|${page.offset || 0}|${page.limit || 100}|${page.order || 'desc'}` : id
  return warm(seriesCache, key, () => series(id, page))
}
export function invalidateSeries(id) {
  for (const k of [...seriesCache.keys()]) {
    if (k === id || k.startsWith(id + '|')) seriesCache.delete(k)
  }
}

// Viewport prefetch (2026-12-19): detail-only warming for the
// first screenful of cards. Budget 12 per route, concurrency 3,
// deduped; hover/tap keep the full prefetchSeries. Skipped on
// save-data / 2g. Queued items drop on route change.
const VP_BUDGET = 12
const VP_CONCURRENCY = 3
let vpRoute = ''
let vpBudget = VP_BUDGET
let vpActive = 0
const vpQueue = []
const vpSeen = new Set()

function vpAllowed() {
  const c = navigator.connection
  if (!c) return true
  if (c.saveData) return false
  return c.effectiveType !== 'slow-2g' && c.effectiveType !== '2g'
}

function vpPump() {
  while (vpActive < VP_CONCURRENCY && vpQueue.length) {
    const id = vpQueue.shift()
    vpActive++
    seriesDetail(id, firstDetailPage())
      .catch(() => {})
      .finally(() => {
        vpActive--
        vpPump()
      })
  }
}

export function enqueueViewportPrefetch(id) {
  if (!id || !vpAllowed()) return
  const route = location.hash
  if (route !== vpRoute) {
    vpRoute = route
    vpBudget = VP_BUDGET
    vpQueue.length = 0
    vpSeen.clear()
  }
  if (vpBudget <= 0 || vpSeen.has(id)) return
  vpSeen.add(id)
  vpBudget--
  vpQueue.push(id)
  vpPump()
}

export function prefetchChapter(id) {
  if (!id) return
  const p = warm(chapterCache, id, chapter)
  // Perf plan P2.6 / revision §2.6: also preload the first two
  // page images, so opening the chapter paints instantly.
  p.then((d) => {
    if (d && d.pages)
      for (const u of d.pages.slice(0, 2)) {
        const im = new Image()
        im.src = px(u, readerWidth())
      }
  }).catch(() => {})
}
export function chapterDetail(id) {
  return warm(chapterCache, id, chapter)
}
export function invalidateChapter(id) {
  chapterCache.delete(id)
}

export function browse({
  text = '',
  tags = [],
  exTags = [],
  statuses = [],
  types = [],
  sort = 'Best Match',
  order = 'Descending',
  official = 'Any',
  anime = 'Any',
  adult = 'Any',
} = {}) {
  const qs = new URLSearchParams({ text, sort, order })
  tags.forEach((t) => qs.append('tag', t))
  exTags.forEach((t) => qs.append('extag', t))
  statuses.forEach((s) => qs.append('status', s))
  types.forEach((t) => qs.append('type', t))
  if (official !== 'Any') qs.set('official', official)
  if (anime !== 'Any') qs.set('anime', anime)
  if (adult !== 'Any') qs.set('adult', adult)
  return api('/api/browse?' + qs)
}

/**
 * Image URL through the Go proxy. w=0 serves the original.
 * Opaque form (/i/<base64url>): the upstream hostname never
 * appears in the URL, so URL filters on filtered networks
 * (college FortiGuard) have no blocked name to match.
 */
export function px(u, w = 0) {
  const bytes = new TextEncoder().encode(u)
  let bin = ''
  bytes.forEach((b) => { bin += String.fromCharCode(b) })
  const token = btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
  return '/i/' + token + (w ? `?w=${w}` : '')
}

/**
 * "Best Pick For You": taste-profile recommendations for the home page.
 * Builds a weighted tag profile from the user's library (2x) and
 * in-progress reads (1.5x), scores a broad browse pool against it,
 * excludes already-known series. Cold start (no signal) returns [].
 */
let picksCache = null
export async function bestPicks() {
  if (picksCache) return picksCache
  const prof = new Map()
  const known = new Set()
  const needDetail = new Set()
  for (const [id, e] of Object.entries(store.library || {})) {
    known.add(id)
    if (e.tags && e.tags.length) {
      for (const t of e.tags) prof.set(t, (prof.get(t) || 0) + 2)
    } else needDetail.add(id)
  }
  for (const id of Object.keys(store.progress || {})) {
    known.add(id)
    needDetail.add(id)
  }
  const ids = [...needDetail].slice(0, 6)
  if (ids.length) {
    const details = await Promise.all(ids.map((id) => series(id).catch(() => null)))
    for (const d of details) {
      if (!d) continue
      const w = store.library[d.id] ? 2 : 1.5
      for (const t of d.tags || []) prof.set(t, (prof.get(t) || 0) + w)
    }
  }
  if (!prof.size) {
    picksCache = []
    return picksCache
  }
  let pool = []
  try {
    pool = (await browse({ sort: 'Popularity', order: 'Descending' })) || []
  } catch {
    picksCache = []
    return picksCache
  }
  picksCache = pool
    .filter((c) => !known.has(c.id))
    .map((c) => {
      let sc = 0
      for (const t of c.tags || []) sc += prof.get(t) || 0
      return { ...c, _score: sc }
    })
    .filter((c) => c._score > 0)
    .sort((a, b) => b._score - a._score)
    .slice(0, 10)
  return picksCache
}

/** Invalidate the picks cache when the taste signal changes. */
export function clearPicksCache() {
  picksCache = null
}

/** Screen-width budget for reader pages. */
export function readerWidth() {
  const w = Math.round((screen.width || 390) * (window.devicePixelRatio || 1))
  return Math.min(1200, Math.max(480, w))
}

/**
 * Similar-manga recommendations, computed from the existing browse API.
 * Score = Jaccard(tag overlap) + author bonus + type bonus.
 * Candidates come from an OR browse over the series' own tags (popularity
 * sorted), so no new backend endpoint is needed.
 */
const simCache = new Map()
export async function similar(s) {
  if (!s || !s.id) return []
  if (simCache.has(s.id)) return simCache.get(s.id)
  const tags = (s.tags || []).slice(0, 4)
  let cands = []
  if (tags.length) {
    try {
      cands = (await browse({ tags, sort: 'Popularity', order: 'Descending' })) || []
    } catch {
      /* fall through empty */
    }
  }
  const tset = new Set(s.tags || [])
  const scored = cands
    .filter((c) => c.id !== s.id)
    .map((c) => {
      const cs = new Set(c.tags || [])
      let inter = 0
      for (const t of tset) if (cs.has(t)) inter++
      const union = tset.size + cs.size - inter
      let score = union ? inter / union : 0
      if (s.author && c.author && s.author === c.author) score += 0.25
      if (s.kind && c.kind && s.kind === c.kind) score += 0.1
      return { ...c, _score: Math.round(score * 100) / 100 }
    })
    .filter((c) => c._score > 0)
    .sort((a, b) => b._score - a._score)
    .slice(0, 8)
  simCache.set(s.id, scored)
  return scored
}

export const QUALITY_WIDTH = QW
export const esc = (s) => String(s ?? '')
