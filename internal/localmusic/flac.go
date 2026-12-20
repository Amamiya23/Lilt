package localmusic

import (
	"errors"
	"io"
	"os"
	"strings"

	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/meta"
)

func probeFLAC(path string, out *Metadata) error {
	stream, file, err := openFLACMetadata(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if stream.Info.SampleRate == 0 {
		return errors.New("localmusic: FLAC has no sample rate")
	}
	duration := int64(stream.Info.NSamples * 1000 / uint64(stream.Info.SampleRate))
	out.DurationMs = duration

	var artists, albumArtists []string
	for _, block := range stream.Blocks {
		switch body := block.Body.(type) {
		case *meta.VorbisComment:
			for _, tag := range body.Tags {
				key := strings.ToUpper(tag[0])
				value := tag[1]
				switch key {
				case "TITLE":
					if out.Title == "" {
						out.Title = value
					}
				case "ARTIST":
					artists = append(artists, value)
				case "ALBUMARTIST":
					albumArtists = append(albumArtists, value)
				case "ALBUM":
					if out.Album == "" {
						out.Album = value
					}
				case "LYRICS", "UNSYNCEDLYRICS":
					if out.EmbeddedLyrics == "" {
						out.EmbeddedLyrics = value
					}
				}
			}
		case *meta.Picture:
			if usablePicture(*body) {
				out.HasEmbeddedCover = true
			}
		}
	}
	if len(artists) > 0 {
		out.Artists = artists
	} else {
		out.Artists = albumArtists
	}
	return nil
}

func extractFLACCover(path string) ([]byte, string, bool) {
	stream, file, err := openFLACMetadata(path)
	if err != nil {
		return nil, "", false
	}
	defer file.Close()
	var first, front *meta.Picture
	for _, block := range stream.Blocks {
		picture, ok := block.Body.(*meta.Picture)
		if !ok || !usablePicture(*picture) {
			continue
		}
		if first == nil {
			first = picture
		}
		if picture.Type == 3 && front == nil {
			front = picture
		}
	}
	selected := first
	if front != nil {
		selected = front
	}
	if selected == nil {
		return nil, "", false
	}
	data := append([]byte(nil), selected.Data...)
	return data, normalizedImageMIME(selected.MIME, data), true
}

func usablePicture(picture meta.Picture) bool {
	return len(picture.Data) > 0 && picture.MIME != "-->"
}

func openFLACMetadata(path string) (*flac.Stream, *os.File, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	offset := int64(0)
	var identity [10]byte
	if n, readErr := file.ReadAt(identity[:], 0); n == 10 && readErr == nil && string(identity[:3]) == "ID3" {
		size := int64(identity[6]&0x7f)<<21 | int64(identity[7]&0x7f)<<14 | int64(identity[8]&0x7f)<<7 | int64(identity[9]&0x7f)
		offset = 10 + size
		if identity[5]&0x10 != 0 {
			offset += 10
		}
	}
	if _, err := file.Seek(offset, io.SeekStart); err != nil {
		file.Close()
		return nil, nil, err
	}
	stream, err := flac.Parse(file)
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return stream, file, nil
}
