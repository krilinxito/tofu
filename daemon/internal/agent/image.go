package agent

import (
	"encoding/base64"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

// Image is a picture in a conversation: its bytes (Claude keeps them in the
// transcript) or the file agy put it in. The path comes from the transcript,
// so it must be checked before it's opened (§12 S13).
type Image struct {
	Data []byte
	Path string
}

// The types browsers show and that can't hold scripts.
var imageTypes = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// ShowableImage tells whether the web app may get an image of this type.
func ShowableImage(mime string) bool { return imageTypes[mime] }

// Image returns the n-th of an item's images.
func (it Item) Image(n int) (Image, bool) {
	if n < 0 || n >= len(it.pics) {
		return Image{}, false
	}
	p := it.pics[n]
	if uri := p.str("uri"); uri != "" {
		path, ok := filePath(uri)
		return Image{Path: path}, ok
	}
	b, err := base64.StdEncoding.DecodeString(p.str("data"))
	return Image{Data: b}, err == nil && len(b) > 0
}

// attach records the images of an item; what can't be shown is only counted.
func (it *Item) attach(mime string, pic fields) {
	if imageTypes[mime] && (pic.str("uri") != "" || pic.str("type") == "base64") {
		it.pics = append(it.pics, pic)
		it.Images = len(it.pics)
	} else {
		it.Files++
	}
}

var drivePath = regexp.MustCompile(`^[A-Za-z]:[/\\]`)

// filePath reads where agy says an image is: a file URL for what the agent
// opened, a plain path for what the user attached. Network paths are refused.
func filePath(uri string) (string, bool) {
	p := uri
	if strings.HasPrefix(uri, "file:") {
		u, err := url.Parse(uri)
		if err != nil || u.Host != "" {
			return "", false
		}
		if p = u.Path; p != "" && drivePath.MatchString(p[1:]) {
			p = p[1:]
		}
	}
	if !drivePath.MatchString(p) && (!strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//")) {
		return "", false
	}
	return filepath.FromSlash(p), true
}
