package player

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"lilt/internal/qqmusic"
)

// DownloadFile fetches st completely, writing it beside path as a .part file
// and renaming it into place once the download is exact.
func DownloadFile(ctx context.Context, st *qqmusic.Stream, path string) error {
	if st == nil || st.URL == "" {
		return errors.New("player: download has no stream")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	part, err := os.CreateTemp(dir, "*.part")
	if err != nil {
		return err
	}
	kept := false
	keep := func(partPath string, n int64) (string, bool) {
		if n <= 0 || st.Size > 0 && n != st.Size {
			return partPath, false
		}
		if os.Rename(partPath, path) != nil {
			return partPath, false
		}
		kept = true
		return path, true
	}
	dl := startDownload(ctx, st.URL, st.Size, part, keep, nil)
	_, readErr := io.Copy(io.Discard, &downloadReader{d: dl})
	dl.Close()
	dl.waitReleased(context.Background())
	if readErr != nil {
		return readErr
	}
	if !kept {
		return errors.New("player: download did not finish")
	}
	info, err := os.Stat(path)
	if err != nil {
		return errors.New("player: download did not finish")
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || st.Size > 0 && info.Size() != st.Size {
		os.Remove(path)
		return errors.New("player: downloaded audio size does not match")
	}
	return nil
}
