package localmusic

import (
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	localEmbeddedCoverPrefix = "local-embedded://"
	localFileCoverPrefix     = "local-file://"
)

var ErrLocalCoverNotFound = errors.New("localmusic: local cover not found")

// EmbeddedCoverURL identifies the cover embedded in a local audio file.
func EmbeddedCoverURL(path string) string {
	return localCoverURL(localEmbeddedCoverPrefix, path)
}

// FileCoverURL identifies a sidecar cover file beside local audio.
func FileCoverURL(path string) string {
	return localCoverURL(localFileCoverPrefix, path)
}

func localCoverURL(prefix, path string) string {
	if absolute, err := filepath.Abs(path); err == nil {
		path = absolute
	}
	return prefix + url.PathEscape(filepath.Clean(path))
}

// ParseLocalCoverURL returns the local path and whether the cover is embedded.
func ParseLocalCoverURL(raw string) (path string, embedded bool, ok bool) {
	switch {
	case strings.HasPrefix(raw, localEmbeddedCoverPrefix):
		path, embedded = strings.TrimPrefix(raw, localEmbeddedCoverPrefix), true
	case strings.HasPrefix(raw, localFileCoverPrefix):
		path = strings.TrimPrefix(raw, localFileCoverPrefix)
	default:
		return "", false, false
	}
	decoded, err := url.PathUnescape(path)
	if err != nil || decoded == "" {
		return "", false, false
	}
	return decoded, embedded, true
}

// ReadLocalCoverURL reads the bytes identified by a local cover URI.
func ReadLocalCoverURL(raw string) ([]byte, error) {
	path, embedded, ok := ParseLocalCoverURL(raw)
	if !ok {
		return nil, ErrLocalCoverNotFound
	}
	if embedded {
		data, _, found := ExtractEmbeddedCover(path)
		if !found {
			return nil, ErrLocalCoverNotFound
		}
		return data, nil
	}
	return os.ReadFile(path)
}

// HasSidecarLyrics reports whether a sibling .lrc exists for audioPath.
func HasSidecarLyrics(audioPath string) bool {
	return findSidecarFile(audioPath, []string{stem(audioPath) + ".lrc"}) != ""
}
