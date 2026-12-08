package main

// Image proxy: the implementation lives in internal/imgproxy; these
// wrappers keep the original call sites working while packages move
// out of main one by one (modularization, 2026-11-04).

import (
	"net/http"

	"weebclone/internal/imgproxy"
)

var imgProxy *imgproxy.Proxy

func initImgProxy(cfg appConfig) {
	imgProxy = imgproxy.New(httpClient)
	// Disk tier (P4.5): fail-soft inside EnableDiskCache, so a
	// bad cache dir never blocks boot.
	imgProxy.EnableDiskCache(cfg.imgCacheDir(), cfg.imgCacheMaxBytes())
}

func imgHandler(w http.ResponseWriter, r *http.Request) { imgProxy.Handler(w, r) }

func learnImgHosts(urls []string) { imgProxy.LearnHosts(urls) }
