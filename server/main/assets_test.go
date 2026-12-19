package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAssetHashesTrackContentAndSkipPerWorldPalettes(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sounds"), 0o755)
	os.WriteFile(filepath.Join(dir, "fx.js"), []byte("one"), 0o644)
	os.WriteFile(filepath.Join(dir, "sounds", "pop.mp3"), []byte("pop"), 0o644)
	os.WriteFile(filepath.Join(dir, "colors.css"), []byte(".a{}"), 0o644)
	first := hashAssetDirectory(dir)
	if len(first["fx.js"]) != 12 || first["sounds/pop.mp3"] == "" {
		t.Fatalf("expected hashes for every file, got %v", first)
	}
	if _, ok := first["colors.css"]; ok {
		t.Fatal("per-world palettes must stay unversioned")
	}
	os.WriteFile(filepath.Join(dir, "fx.js"), []byte("two"), 0o644)
	second := hashAssetDirectory(dir)
	if second["fx.js"] == first["fx.js"] || second["sounds/pop.mp3"] != first["sounds/pop.mp3"] {
		t.Fatal("only changed files get new versions")
	}
}

func TestOnlyCurrentAssetVersionsAreCachedForever(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "fx.js"), []byte("console.log(1)"), 0o644)
	hashes := hashAssetDirectory(dir)
	handler := assetHandler(dir, func() map[string]string { return hashes })
	for url, want := range map[string]string{
		"/assets/fx.js?v=" + hashes["fx.js"]: "public, max-age=31536000, immutable",
		"/assets/fx.js?v=stale":              "no-cache",
		"/assets/fx.js":                      "no-cache",
	} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest("GET", url, nil))
		if response.Code != 200 || response.Header().Get("Cache-Control") != want {
			t.Fatalf("%s: status %d cache %q, want %q", url, response.Code, response.Header().Get("Cache-Control"), want)
		}
	}
}

func TestPageHeaderReferencesVersionedAssets(t *testing.T) {
	var out bytes.Buffer
	if err := tmpl.ExecuteTemplate(&out, "page-header", nil); err != nil {
		t.Fatal(err)
	}
	page := out.String()
	for _, name := range []string{"htmx.min.js", "ws.js", "fx.js", "canvas.js", "game-shell.js", "gestures.js", "style.css", "play.css"} {
		if !strings.Contains(page, `"/assets/`+name+`?v=`+assetHashes()[name]+`"`) {
			t.Fatalf("page header should version %s", name)
		}
	}
	if !strings.Contains(page, `href="/assets/colors.css"`) {
		t.Fatal("colors.css is served per world and must stay unversioned")
	}
}
