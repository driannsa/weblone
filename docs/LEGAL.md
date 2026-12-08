# Legal posture — DRAFT, needs owner sign-off

> ⚠️ **Draft.** This document and the `/privacy` and `/terms`
> pages are drafts written for the owner's review. They are not
> legal advice, and the positions below are not final until the
> owner signs off.

## What this service does

weebclone is a personal, single-operator manga reader. It
indexes metadata from public catalog pages (WeebCentral,
MangaPill), merges duplicate listings into one catalog, and
proxies page images from the original hosts so the reader works
on restricted networks. It does not host, store, or redistribute
page images: images flow through the proxy from the source CDN
and are cached only transiently in memory.

## Exposure the owner should understand

1. **Copyright.** The catalogs and images belong to their
   respective publishers and licensors. Indexing metadata and
   hotlink-proxying images for personal use sits in a grey area
   in most jurisdictions; operating the service publicly, or for
   other users, increases exposure materially. The service is
   deployed for personal use.
2. **Terms of service of upstream sites.** Scraping may breach
   the upstream sites' terms even where it breaches no law. The
   mitigations in place: conservative rate limits, a shared
   cache so repeated reads do not re-hit upstream, and no
   redistribution of content.
3. **MAL API terms.** MyAnimeList sync uses the official API
   with the user's own account and the app credentials the owner
   registered. Tokens are stored encrypted at rest and are only
   ever used for the account that granted them (per-account
   isolation is enforced and tested).
4. **Privacy.** The service keeps no accounts of its own. What
   it stores: the merged catalog (public metadata), per-account
   MAL OAuth tokens (encrypted), reading policies/choices made
   through the UI, and operational logs (which never contain
   tokens or cookies). The `/privacy` page states this for
   visitors; `/terms` states the terms of use. Both are drafts.

## Takedown posture

If a rights holder objects, the pragmatic response is to remove
the affected source or titles promptly. The merge engine's
per-series `ignore` policy and the source kill-switch
(`WEEB_DISABLE_SOURCES`) make that a configuration change, not a
code change.

## Sign-off checklist (owner)

- [ ] Read and approve `/privacy` and `/terms` wording.
- [ ] Decide whether the deployment stays personal-only.
- [ ] Confirm the MAL developer-app registration details match
      this document.
