// Hero quote pool for weeb-clone.
//
// This file is refreshed by Muse on a daily schedule: the flavor quotes
// below get swapped for a fresh set every morning, so the hero never sits
// on the same lines forever. Only this file changes in a refresh — the
// personalized quotes (library titles, chapters read) are built in App.vue.
//
// Shape: each entry is { t: title HTML (one <span class="grad">…</span>
// highlight), s: subtitle text }. Keep them short, punchy, and in voice:
// playful manga-reader humor, no cruelty, no spoilers for real series.

export const timeQuotes = {
  morning: [
    {
      t: 'The sunrise <span class="grad">opened the cover page.</span>',
      s: 'Golden light, dramatic framing, zero regrets.',
    },
    {
      t: 'Your alarm <span class="grad">spoiled the cliffhanger by ringing.</span>',
      s: 'You will read the next chapter standing up.',
    },
    {
      t: 'The toaster <span class="grad">popped up a plot twist.</span>',
      s: 'Crisp on the outside, shocking in the middle.',
    },
  ],
  afternoon: [
    {
      t: 'The rain <span class="grad">tapped the window like a recap.</span>',
      s: 'Previously, on your reading list...',
    },
    {
      t: 'A butterfly <span class="grad">landed on the cliffhanger.</span>',
      s: 'It refuses to move until the next update.',
    },
    { t: 'The elevator <span class="grad">took you to the next chapter.</span>', s: 'No stairs. Only rising tension.' },
  ],
  evening: [
    {
      t: 'The moon <span class="grad">asked for a reading recommendation.</span>',
      s: 'You gave it a 400-chapter epic. It blinked.',
    },
    {
      t: 'Your blanket <span class="grad">declared a reread marathon.</span>',
      s: 'Snacks approved. Sleep postponed indefinitely.',
    },
    { t: 'A firefly <span class="grad">lit up the final page.</span>', s: 'Small light, big feelings.' },
  ],
  night: [
    {
      t: 'The stars <span class="grad">whispered the next chapter.</span>',
      s: 'You promised just one more. They believed you.',
    },
    {
      t: 'Your slippers <span class="grad">snuck off to read ahead.</span>',
      s: 'They know the ending. They are not telling.',
    },
    {
      t: 'A moth <span class="grad">flew into the reading lamp.</span>',
      s: 'It wanted the plot twist too. Join the queue.',
    },
  ],
}

export const wildcards = [
  { t: 'A librarian <span class="grad">shushed the plot twist.</span>', s: 'Too loud. The secret is out anyway.' },
  {
    t: 'The dragon <span class="grad">hoarded unread volumes instead.</span>',
    s: 'Gold is old news. Backlog is forever.',
  },
  {
    t: 'A robot <span class="grad">cried at the finale.</span>',
    s: 'Its circuits were not prepared. Neither were you.',
  },
  {
    t: 'The gardener <span class="grad">grew a cliffhanger overnight.</span>',
    s: 'Water it daily. It only gets taller.',
  },
  { t: 'A pirate <span class="grad">hid treasure in the footnotes.</span>', s: 'X marks the appendix. Bring a map.' },
  {
    t: 'The chef <span class="grad">seasoned the plot with a twist.</span>',
    s: 'A pinch of betrayal. Serve immediately.',
  },
  {
    t: 'A detective <span class="grad">solved the case in chapter three.</span>',
    s: 'The rest is just vibes and monologues.',
  },
  {
    t: 'The barista <span class="grad">drew a latte-art cliffhanger.</span>',
    s: 'It dissolves in five sips. Read fast.',
  },
]
