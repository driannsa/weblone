package main

// MangaDot adapter: the stub lives in internal/sources/mangadot;
// this alias keeps the pending error name working for the tests
// (modularization, 2026-11-04).

import "weebclone/internal/sources/mangadot"

var errMangaDotPending = mangadot.ErrPending
