package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Static assets are fingerprinted by content so deploys reach browsers that
// cannot easily hard refresh (iOS Safari, Home Screen apps).
//
// Templates reference assets with {{asset "fx.js"}}, which renders
// /assets/fx.js?v=<content hash>. A request carrying the current hash may be
// cached forever; anything else (old hashes, unversioned URLs such as sounds
// loaded from JS, per-world colors.css) must revalidate on every use. Hashing
// content rather than a build ID keeps unchanged files cached across deploys,
// and lets the hub and every world runtime compute identical URLs.
const assetDirectory = "./assets"

// Per-world palettes share this path but differ by process, so they are never
// fingerprinted.
var unversionedAssets = map[string]bool{"colors.css": true}

var assetHashes = sync.OnceValue(func() map[string]string {
	return hashAssetDirectory(assetDirectory)
})

func hashAssetDirectory(dir string) map[string]string {
	hashes := map[string]string{}
	filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		name, _ := filepath.Rel(dir, path)
		name = filepath.ToSlash(name)
		if unversionedAssets[name] {
			return nil
		}
		sum := sha256.Sum256(content)
		hashes[name] = hex.EncodeToString(sum[:])[:12]
		return nil
	})
	return hashes
}

func assetURL(name string) string {
	if hash, ok := assetHashes()[name]; ok {
		return "/assets/" + name + "?v=" + hash
	}
	return "/assets/" + name
}

func assetHandler(dir string, hashes func() map[string]string) http.Handler {
	files := http.StripPrefix("/assets/", http.FileServer(http.Dir(dir)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		setAssetCacheHeaders(w, r, hashes())
		files.ServeHTTP(w, r)
	})
}

func setAssetCacheHeaders(w http.ResponseWriter, r *http.Request, hashes map[string]string) {
	name := strings.TrimPrefix(r.URL.Path, "/assets/")
	if version := r.URL.Query().Get("v"); version != "" && version == hashes[name] {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
}
