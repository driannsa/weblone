<template>
  <div class="wrap legal">
    <p class="draft-note" role="note">Draft — pending the site owner's sign-off.</p>

    <template v-if="page === 'privacy'">
      <h1>Privacy</h1>
      <p>This is a personal manga reader. It has no accounts of
        its own and does not track you for advertising.</p>
      <h2>What is stored</h2>
      <ul>
        <li>A catalog of public series metadata (titles, covers,
          chapter lists) merged from public sources.</li>
        <li>If you log in with MyAnimeList: your MAL OAuth tokens,
          stored encrypted, used only to sync your own library —
          never another account's. You can disconnect at any time
          from the Library page, which deletes the tokens.</li>
        <li>Choices you make in the interface (bookmarks and
          reading progress live in your own browser).</li>
        <li>Operational logs for debugging, which never contain
          tokens or session cookies.</li>
      </ul>
      <h2>Third parties</h2>
      <p>Page images are fetched from the original hosting sites
        through this server's proxy, so those sites see the
        server's address, not yours. MyAnimeList receives the API
        calls your sync makes.</p>
    </template>

    <template v-else>
      <h1>Terms of use</h1>
      <p>This site is a personal project, provided as-is, with no
        warranty and no guarantee of availability.</p>
      <ul>
        <li>All series, artwork and text belong to their
          respective publishers and licensors.</li>
        <li>Content is indexed from public sources for personal
          reading. If you are a rights holder and want something
          removed, contact the operator and it will be removed.</li>
        <li>MyAnimeList sync is optional and uses the official
          MyAnimeList API under your own account.</li>
      </ul>
    </template>
  </div>
</template>

<script setup>
defineProps({ page: { type: String, default: 'privacy' } })
</script>
