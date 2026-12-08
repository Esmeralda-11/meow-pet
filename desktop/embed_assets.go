package main

import (
	"embed"
	"io/fs"
	"path"
	"strings"
)

//go:embed all:embedded
var embeddedAssets embed.FS

func readEmbeddedFile(rel string) ([]byte, bool) {
	clean := strings.TrimPrefix(path.Clean("/"+rel), "/")
	if clean == "" || strings.HasPrefix(clean, "..") {
		return nil, false
	}
	b, err := embeddedAssets.ReadFile("embedded/" + clean)
	if err != nil || len(b) == 0 {
		return nil, false
	}
	return b, true
}

func hasEmbeddedFile(rel string) bool {
	clean := strings.TrimPrefix(path.Clean("/"+rel), "/")
	if clean == "" || strings.HasPrefix(clean, "..") {
		return false
	}
	st, err := fs.Stat(embeddedAssets, "embedded/"+clean)
	return err == nil && !st.IsDir()
}
