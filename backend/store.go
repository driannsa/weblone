package main

// SQLite metadata store: the implementation lives in internal/store;
// these aliases and the wrapper keep the original names working
// while packages move out of main one by one (modularization,
// 2026-11-04). The import is aliased because package main has a
// global variable named store.

import intstore "weebclone/internal/store"

type Store = intstore.Store

type SeriesRow = intstore.SeriesRow
type SourceSeriesRow = intstore.SourceSeriesRow
type ChapterRow = intstore.ChapterRow
type VariantRow = intstore.VariantRow
type CandidateRow = intstore.CandidateRow

func openStore(path string) (*Store, error) { return intstore.Open(path) }
