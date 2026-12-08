// Web-vitals beacon (perf plan P6.2): reports LCP, CLS, FCP and
// TTFB to /api/vitals, which logs and counts them. Hand-rolled on
// PerformanceObserver so the bundle grows by ~1KB instead of a
// dependency. INP is skipped: without the web-vitals library's
// attribution logic the raw event-timing value is misleading.
export function initVitals() {
  const send = (name, value) => {
    try {
      const body = JSON.stringify({ name, value: Math.round(value * 1000) / 1000, route: location.hash || '/' })
      if (navigator.sendBeacon) navigator.sendBeacon('/api/vitals', new Blob([body], { type: 'application/json' }))
      else fetch('/api/vitals', { method: 'POST', body, keepalive: true }).catch(() => {})
    } catch {
      /* vitals must never break the app */
    }
  }
  try {
    const nav = performance.getEntriesByType('navigation')[0]
    if (nav) send('TTFB', nav.responseStart)
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) send('FCP', e.startTime)
    }).observe({ type: 'paint', buffered: true })
    let lcp = 0
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) lcp = e.startTime
    }).observe({ type: 'largest-contentful-paint', buffered: true })
    let cls = 0
    new PerformanceObserver((list) => {
      for (const e of list.getEntries()) if (!e.hadRecentInput) cls += e.value
    }).observe({ type: 'layout-shift', buffered: true })
    addEventListener('visibilitychange', () => {
      if (document.visibilityState === 'hidden') {
        if (lcp) send('LCP', lcp)
        send('CLS', cls)
      }
    })
  } catch {
    /* PerformanceObserver unavailable: no vitals */
  }
}
