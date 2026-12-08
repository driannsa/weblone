package main

// Multi-source layer (docs/MERGE-SOURCE-DESIGN.md). The contract
// itself — types, interfaces, registry — lives in internal/source;
// these aliases and wrappers keep the rest of the backend referring
// to it by the original names while packages move out of main one by
// one (modularization, 2026-11-04).

import "weebclone/internal/source"

type SourceSeries = source.Series
type SourceChapter = source.Chapter
type SourceUpdate = source.Update
type BrowseFilter = source.BrowseFilter

type Source = source.Source
type ListSource = source.ListSource
type BrowseSource = source.BrowseSource

func registerSource(s Source)     { source.Register(s) }
func getSource(id string) Source  { return source.Get(id) }
func sourcesByPriority() []Source { return source.ByPriority() }
func allSources() []Source        { return source.All() }
