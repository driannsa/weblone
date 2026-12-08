// MyAnimeList two-way library sync.
//
// The local library stays in localStorage (store.js); MAL is the
// shared truth across devices. Merge rules: a series present on both
// sides keeps the HIGHER chapter progress (never lowered), a
// local-only series is added to MAL, a MAL-only series is imported
// into the local library, and nothing is ever deleted on either
// side. Series with no MAL id in the catalog are skipped + counted.
import { seriesDetail, malList, malUpdate, malResolve, malResolveTitles } from './api.js'
import { store } from './store.js'

const sleep = (ms) => new Promise((r) => setTimeout(r, ms))

// Furthest chapter read locally, as a whole chapter number: the max
// over explicitly-read chapters and the chapter just before the
// resume pointer.
function localProgress(detail) {
  const chs = detail.chapters || []
  let best = 0
  for (const ch of chs) {
    if (store.read[ch.id] && typeof ch.number === 'number') {
      best = Math.max(best, ch.number)
    }
  }
  const p = store.progress[detail.id]
  if (p && p.chapterId) {
    // The pointer names the next chapter to read, by canonical id
    // or by chosen variant id depending on who set it; everything
    // numbered below it counts as read. (The chapter list arrives
    // newest-first, so compare numbers, never positions.)
    const ptr = chs.find((c) => c.id === p.chapterId || c.chosen_variant_id === p.chapterId)
    if (ptr && typeof ptr.number === 'number') {
      for (const ch of chs) {
        if (typeof ch.number === 'number' && ch.number < ptr.number) {
          best = Math.max(best, ch.number)
        }
      }
    }
  }
  return Math.floor(best)
}

// Reflect a tracker-side progress count locally: mark every chapter
// up to it as read and point the resume marker at the next one.
// The catalog lists chapters newest-first, so work on an ascending
// copy: read on MAL until chapter 7 means chapters 1-7 marked read
// here, and the resume marker on chapter 8 — never on the newest
// chapter in the list. The marker stores the chapter's chosen
// variant id, the same key the reader's own progress uses.
function applyPull(detail, count) {
  const chs = (detail.chapters || []).filter((ch) => typeof ch.number === 'number').sort((a, b) => a.number - b.number)
  let next = null
  let last = null
  for (const ch of chs) {
    if (ch.number <= count) {
      store.read[ch.id] = 1
      last = ch
    } else {
      next = ch
      break
    }
  }
  if (next) store.progress[detail.id] = { chapterId: next.chosen_variant_id || next.id, label: 'Next chapter', at: Date.now() }
  else if (last) store.progress[detail.id] = { chapterId: last.chosen_variant_id || last.id, label: 'Last chapter', at: Date.now() }
}

export async function syncMal(onStep) {
  const report = { pushed: 0, pulled: 0, added: 0, imported: 0, skipped: 0, unmapped: 0, errors: [] }
  const remote = await malList()
  const byMal = new Map()
  for (const e of remote.data || []) byMal.set(e.node.id, e)
  const seenMal = new Set()

  // Local library -> MAL.
  const libIDs = Object.keys(store.library)
  for (let i = 0; i < libIDs.length; i++) {
    const sid = libIDs[i]
    onStep?.(`Checking ${store.library[sid].title || 'series'} — ${i + 1} of ${libIDs.length} in library`)
    let detail
    try {
      detail = await seriesDetail(sid)
    } catch {
      report.errors.push({ title: store.library[sid].title || sid, message: 'could not load series' })
      continue
    }
    const malId = detail.mal_id
    if (!malId) {
      report.skipped++
      continue
    }
    seenMal.add(malId)
    // Cover fallback: a series our sources don't carry can
    // have an empty catalog cover; MAL's own art fills it.
    // A non-empty catalog cover is never overwritten.
    const rEntry = byMal.get(malId)
    if (rEntry && !store.library[sid].cover) {
      const pic = malCover(rEntry)
      if (pic) store.library[sid].cover = pic
    }
    const local = localProgress(detail)
    const r = byMal.get(malId)
    if (!r) {
      try {
        await malUpdate(malId, {
          status: local > 0 ? 'reading' : 'plan_to_read',
          num_chapters_read: local,
        })
        report.added++
      } catch (e) {
        report.errors.push({ title: detail.title, message: shortErr(e) })
      }
      await sleep(300)
      continue
    }
    const remoteCount = r.list_status?.num_chapters_read || 0
    const merged = Math.max(local, remoteCount)
    if (merged > remoteCount) {
      const fields = { num_chapters_read: merged }
      const total = r.node.num_chapters || 0
      if (total > 0 && merged >= total) fields.status = 'completed'
      else if (r.list_status?.status === 'plan_to_read' && merged > 0) fields.status = 'reading'
      try {
        await malUpdate(malId, fields)
        report.pushed++
      } catch (e) {
        report.errors.push({ title: detail.title, message: shortErr(e) })
      }
      await sleep(300)
    } else if (remoteCount > local) {
      applyPull(detail, remoteCount)
      report.pulled++
    }
  }

  // MAL -> local library (entries the app has never seen).
  const missing = [...byMal.keys()].filter((id) => !seenMal.has(id))
  const doImport = async (malId, hit) => {
    const pic = malCover(byMal.get(malId))
    if (store.library[hit.series_id]) {
      // Already here: only an empty cover may be filled,
      // from MAL's art when the catalog has none.
      const e = store.library[hit.series_id]
      if (!e.cover && pic) e.cover = pic
      return
    }
    store.library[hit.series_id] = {
      title: hit.title,
      cover: hit.cover || pic,
      tags: [],
      addedAt: Date.now(),
    }
    report.imported++
    const rc = byMal.get(malId).list_status?.num_chapters_read || 0
    if (rc > 0) {
      try {
        applyPull(await seriesDetail(hit.series_id), rc)
      } catch {
        /* progress pull is best effort */
      }
    }
  }
  if (missing.length) {
    onStep?.(`Checking ${missing.length} MAL entries against this catalog`)
    let res = null
    try {
      res = await malResolve([], missing)
    } catch (e) {
      report.errors.push({ title: 'MAL import', message: shortErr(e) })
    }
    const unresolved = []
    for (const malId of missing) {
      const hit = res?.by_mal?.[String(malId)]
      if (hit) await doImport(malId, hit)
      else unresolved.push(malId)
    }
    // Title fallback: MAL's own title variants (main + EN + JP +
    // synonyms) matched against the catalog's titles and aliases.
    // The backend accepts a match only when the candidate's MAL id
    // verifies equal, so a shared title can't import the wrong work.
    for (let i = 0; i < unresolved.length; i += 10) {
      const batch = unresolved.slice(i, i + 10)
      onStep?.(`Matching MAL entries by title — ${i + batch.length} of ${unresolved.length}`)
      let out = null
      try {
        out = await malResolveTitles(batch.map((id) => ({ mal_id: id, titles: titleSet(byMal.get(id)) })))
      } catch {
        /* failures land in unmapped below */
      }
      for (const malId of batch) {
        const hit = out?.matches?.[String(malId)]
        if (hit) await doImport(malId, hit)
        else report.unmapped++
      }
    }
  }
  return report
}

// malCover is the entry's own MAL cover art (large preferred),
// used only where the catalog cover is empty.
function malCover(entry) {
  const p = entry && entry.node && entry.node.main_picture
  return (p && (p.large || p.medium)) || ''
}

// titleSet assembles every title MAL knows for one entry: the main
// title plus its alternative titles (English, Japanese, synonyms).
function titleSet(entry) {
  const t = entry.node.alternative_titles || {}
  const all = [entry.node.title, t.en, t.ja, ...(t.synonyms || [])]
  return [...new Set(all.filter((x) => x && x.trim()))]
}

function shortErr(e) {
  const m = (e && e.message) || 'unknown error'
  return m.length > 90 ? m.slice(0, 90) + '…' : m
}

// Summary as parts: the UI bolds the first and joins the rest with
// " · ". Errors are NOT part of the summary — they get their own
// line (errorText) so the failing series is named.
export function reportParts(r) {
  const parts = []
  if (r.added) parts.push(`${r.added} added to MAL`)
  if (r.pushed) parts.push(`${r.pushed} progress updates pushed`)
  if (r.pulled) parts.push(`${r.pulled} progress updates pulled`)
  if (r.imported) parts.push(`${r.imported} imported from MAL`)
  if (r.skipped) parts.push(`${r.skipped} skipped (no MAL match)`)
  if (r.unmapped) parts.push(`${r.unmapped} on MAL not in this catalog`)
  return parts.length ? parts : ['Already in sync']
}

export function errorText(r) {
  if (!r.errors.length) return ''
  const first = r.errors[0]
  if (r.errors.length === 1) {
    return `Couldn't update ${first.title} — ${first.message}.`
  }
  return `${r.errors.length} series couldn't be updated — first: ${first.title} (${first.message}).`
}
