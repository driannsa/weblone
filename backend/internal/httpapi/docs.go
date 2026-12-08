package httpapi

import _ "embed"

// openapiSpec is the API contract (plan §3.7), served at
// /api/openapi.yaml. Keep it in step with the routes in
// httpapi.go; the docs page below renders from it.
//
//go:embed openapi.yaml
var openapiSpec []byte

// docsHTML is a minimal, self-contained index over the spec: it
// fetches /api/openapi.yaml and lists the paths. It intentionally
// avoids an external renderer (Redoc/Scalar via CDN would fight
// the site's own CSP and add a supply-chain dependency).
const docsHTML = `<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>WeebClone API docs</title>
<style>body{font-family:system-ui,sans-serif;max-width:52rem;margin:2rem auto;padding:0 1rem}code{background:#eee;padding:.1em .3em;border-radius:.25em}li{margin:.3em 0}</style>
</head>
<body>
<h1>WeebClone API</h1>
<p>Machine-readable spec: <a href="/api/openapi.yaml">/api/openapi.yaml</a> (OpenAPI 3.1).</p>
<ul id="paths"><li>Loading…</li></ul>
<script>
fetch('/api/openapi.yaml').then(r => r.text()).then(t => {
  const paths = [...t.matchAll(/^  (\/\S+):$/gm)].map(m => m[1]);
  document.getElementById('paths').innerHTML =
    paths.map(p => '<li><code>' + p + '</code></li>').join('');
}).catch(e => {
  document.getElementById('paths').innerHTML = '<li>Could not load the spec.</li>';
});
</script>
</body>
</html>`
