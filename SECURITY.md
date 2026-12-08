# Security policy

## Reporting a vulnerability

Email the operator at the address on the site owner's GitHub
profile (github.com/driannsa) with the subject
`weebclone security`. Please include steps to reproduce and the
impact you believe it has. This is a personal project: expect
an acknowledgement within a few days, not hours.

Do not open a public issue for a vulnerability that exposes
user data (in practice: MyAnimeList tokens or session cookies).

## Scope notes

- The catalog API is public and unauthenticated by design.
- MAL sync is per-account: a session must only ever be able to
  reach its own account's tokens and library. A way to reach
  another account's data is the most serious class of bug here
  and is covered by a dedicated isolation test.
- Secrets are documented in `docs/SECRETS.md`. None are ever
  committed; `.env.example` carries empty values only.

## Supported versions

Only the latest `main` / latest tagged release is supported.
