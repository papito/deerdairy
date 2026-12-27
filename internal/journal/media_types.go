package journal

import (
	"bytes"
	"encoding/binary"
	"mime"
	"slices"
	"strings"
)

const (
	unknownType  = "application/octet-stream"
	maxMediaType = 255 // bytes
	startSize    = 512 // bytes. An image is recognized by the start of its file
)

var imageTypes = []string{"image/jpeg", "image/png", "image/gif", "image/webp", "image/avif", "image/heic"}

// IsImage tells whether a file can be shown as an image, from the type that AddAttachment has given it. Every other file can only be
// saved, even if its type starts with "image/".
func IsImage(mediaType string) bool { return slices.Contains(imageTypes, mediaType) }

func typeOf(claimed string, start []byte) string {
	if found := imageType(start); found != "" {
		return found
	}
	mediaType, _, err := mime.ParseMediaType(claimed)
	if err != nil || len(mediaType) > maxMediaType || IsImage(mediaType) {
		return unknownType
	}
	return mediaType
}

func imageType(start []byte) string {
	switch text := string(start); {
	case strings.HasPrefix(text, "\xff\xd8\xff"):
		return "image/jpeg"
	case strings.HasPrefix(text, "\x89PNG\r\n\x1a\n"):
		return "image/png"
	case strings.HasPrefix(text, "GIF87a"), strings.HasPrefix(text, "GIF89a"):
		return "image/gif"
	case strings.HasPrefix(text, "RIFF") && strings.HasPrefix(text[min(8, len(text)):], "WEBP"):
		return "image/webp"
	}
	return imageTypeOfBrands(start)
}

// imageTypeOfBrands recognizes AVIF and HEIC. Such a file starts like an MP4 video, with a list of the formats that it follows.
func imageTypeOfBrands(start []byte) string {
	if len(start) < 8 || !bytes.Equal(start[4:8], []byte("ftyp")) {
		return ""
	}
	end := min(int64(binary.BigEndian.Uint32(start)), int64(len(start)))
	for i := int64(8); i+4 <= end; i += 4 {
		switch string(start[i : i+4]) {
		case "avif", "avis":
			return "image/avif"
		case "heic", "heix", "heim", "heis", "hevc", "hevx", "hevm", "hevs":
			return "image/heic"
		}
	}
	return ""
}
