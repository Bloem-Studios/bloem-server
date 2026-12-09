//go:build !silo_node

package imageutil

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/h2non/bimg"
)

// maxSVGEmbeddedRasters bounds the rasters one SVG may embed.
const maxSVGEmbeddedRasters = 64

// svgEmbeddedRasters returns the size of each raster an SVG embeds, so its
// decode can be charged to the budget, and refuses an SVG whose embedded
// resources it cannot account for.
//
// librsvg decodes an <image> or <feImage> at the embedded raster's own size,
// whatever the canvas declares, so a 1x1 SVG can hold a raster of gigabytes.
// Without a base URL, which libvips never gives it, librsvg loads only data:
// URLs, so those are the only resources that matter. A data: PNG or JPEG on
// an image element is sized from its header. Everything else that could make
// librsvg decode embedded content is refused: a data: URL anywhere else
// (another document through <use>, a paint server or CSS), an embedded SVG,
// entities that add markup, CSS escapes, compressed SVG, and anything this
// parser cannot read the way librsvg would.
func svgEmbeddedRasters(data []byte) ([]bimg.ImageSize, error) {
	if len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b {
		return nil, svgRefusal("is compressed")
	}
	decoder := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	decoder.Strict = true
	decoder.CharsetReader = svgCharsetReader
	decoder.Entity = map[string]string{}
	var sizes []bimg.ImageSize
	var open []string
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return sizes, nil
		}
		if err != nil {
			return nil, svgRefusal("is not XML this server reads")
		}
		switch token := token.(type) {
		case xml.Directive:
			if err := svgDeclareEntities(string(token), decoder.Entity); err != nil {
				return nil, err
			}
		case xml.StartElement:
			open = append(open, token.Name.Local)
			for _, attr := range token.Attr {
				if attr.Name.Local != "href" {
					if svgTextLoadsResource(attr.Value) {
						return nil, svgRefusal("references an embedded resource")
					}
					continue
				}
				size, ok, err := svgHrefRaster(token.Name.Local, attr.Value)
				if err != nil {
					return nil, err
				}
				if ok {
					if sizes = append(sizes, size); len(sizes) > maxSVGEmbeddedRasters {
						return nil, svgRefusal("embeds too many images")
					}
				}
			}
		case xml.EndElement:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		case xml.ProcInst:
			// <?xml-stylesheet href=...?> loads CSS as librsvg reads it.
			if svgTextLoadsResource(string(token.Inst)) {
				return nil, svgRefusal("references an embedded resource")
			}
		case xml.CharData:
			if len(open) > 0 && open[len(open)-1] == "style" && svgTextLoadsResource(string(token)) {
				return nil, svgRefusal("references an embedded resource")
			}
		}
	}
}

func svgRefusal(reason string) error {
	return fmt.Errorf("%w: SVG %s", ErrInvalidImage, reason)
}

// svgHrefRaster reads one href. A fragment or a URL librsvg will not load
// is no raster; a data: PNG or JPEG on an image element is sized; any other
// data: URL is refused.
func svgHrefRaster(element, value string) (bimg.ImageSize, bool, error) {
	ref := svgURLText(value)
	if len(ref) < 5 || !strings.EqualFold(ref[:5], "data:") {
		return bimg.ImageSize{}, false, nil
	}
	if element != "image" && element != "feImage" {
		return bimg.ImageSize{}, false, svgRefusal("embeds a document")
	}
	meta, payload, found := strings.Cut(ref[5:], ",")
	if !found {
		return bimg.ImageSize{}, false, svgRefusal("has an unreadable data URL")
	}
	payload, _, _ = strings.Cut(payload, "#")
	raw := svgPercentDecode(payload)
	if strings.HasSuffix(strings.ToLower(strings.ReplaceAll(meta, " ", "")), ";base64") {
		decoded, err := svgForgivingBase64(raw)
		if err != nil {
			return bimg.ImageSize{}, false, svgRefusal("has an unreadable data URL")
		}
		raw = decoded
	}
	switch bimg.DetermineImageType(raw) {
	case bimg.PNG, bimg.JPEG:
	default:
		return bimg.ImageSize{}, false, svgRefusal("embeds an image that is not PNG or JPEG")
	}
	size, err := bimg.NewImage(raw).Size()
	if err != nil || size.Width <= 0 || size.Height <= 0 {
		return bimg.ImageSize{}, false, svgRefusal("embeds an unreadable image")
	}
	return size, true, nil
}

// svgURLText is a URL as librsvg's URL parser reads it: tabs and newlines
// anywhere are dropped, and spaces and control characters at either end.
func svgURLText(value string) string {
	value = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(value)
	return strings.TrimFunc(value, func(r rune) bool { return r <= ' ' })
}

// svgTextLoadsResource reports whether CSS or an attribute value could name
// a data: URL. A backslash is refused too: a CSS escape can spell one.
func svgTextLoadsResource(text string) bool {
	return strings.Contains(text, `\`) || strings.Contains(strings.ToLower(svgURLText(text)), "data:")
}

// svgDeclareEntities adds a DOCTYPE's internal entities to entities, the
// decoder's table, so references to them are expanded as librsvg expands
// them. An entity that adds markup or references, a parameter entity and an
// external entity are refused.
func svgDeclareEntities(directive string, entities map[string]string) error {
	rest := directive
	for {
		index := strings.Index(rest, "<!ENTITY")
		if index < 0 {
			return nil
		}
		rest = strings.TrimLeft(rest[index+len("<!ENTITY"):], " \t\r\n")
		if strings.HasPrefix(rest, "%") {
			return svgRefusal("declares a parameter entity")
		}
		end := strings.IndexAny(rest, " \t\r\n")
		if end <= 0 {
			return svgRefusal("declares an unreadable entity")
		}
		name := rest[:end]
		rest = strings.TrimLeft(rest[end:], " \t\r\n")
		if rest == "" || (rest[0] != '"' && rest[0] != '\'') {
			return svgRefusal("declares an external entity")
		}
		closing := strings.IndexByte(rest[1:], rest[0])
		if closing < 0 {
			return svgRefusal("declares an unreadable entity")
		}
		value := rest[1 : closing+1]
		if strings.ContainsAny(value, "<&%") {
			return svgRefusal("declares an entity with markup")
		}
		entities[name] = value
		rest = rest[closing+2:]
	}
}

// svgPercentDecode decodes %XX escapes and keeps any other % as it is, as a
// data: URL body is read.
func svgPercentDecode(text string) []byte {
	out := make([]byte, 0, len(text))
	for i := 0; i < len(text); i++ {
		if text[i] == '%' && i+2 < len(text) && isHex(text[i+1]) && isHex(text[i+2]) {
			out = append(out, unhex(text[i+1])<<4|unhex(text[i+2]))
			i += 2
			continue
		}
		out = append(out, text[i])
	}
	return out
}

func isHex(c byte) bool {
	return ('0' <= c && c <= '9') || ('a' <= c && c <= 'f') || ('A' <= c && c <= 'F')
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	default:
		return c - '0'
	}
}

// svgForgivingBase64 decodes base64 the way a data: URL body is decoded:
// ASCII whitespace is ignored and padding is optional.
func svgForgivingBase64(data []byte) ([]byte, error) {
	compact := bytes.Map(func(r rune) rune {
		switch r {
		case ' ', '\t', '\n', '\f', '\r':
			return -1
		}
		return r
	}, data)
	if len(compact)%4 == 0 {
		compact = bytes.TrimSuffix(compact, []byte("="))
		compact = bytes.TrimSuffix(compact, []byte("="))
	}
	return base64.RawStdEncoding.DecodeString(string(compact))
}

// svgCharsetReader reads the single-byte encodings SVG exporters declare
// besides UTF-8. Any other encoding is refused.
func svgCharsetReader(label string, input io.Reader) (io.Reader, error) {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "us-ascii", "ascii", "iso-8859-1", "iso_8859-1", "latin1", "l1", "windows-1252", "cp1252":
	default:
		return nil, fmt.Errorf("unsupported encoding %q", label)
	}
	raw, err := io.ReadAll(input)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(raw))
	for _, b := range raw {
		out = utf8.AppendRune(out, rune(b))
	}
	return bytes.NewReader(out), nil
}

// svgCanvasLimit is the pixels left for an SVG's canvas once its embedded
// rasters are counted against limit, what one source may cost.
func svgCanvasLimit(limit int64, embedded []bimg.ImageSize) (int64, error) {
	for _, size := range embedded {
		limit -= int64(size.Width) * int64(size.Height)
	}
	if limit <= 0 {
		return 0, svgRefusal("embeds images larger than this server accepts")
	}
	return limit, nil
}

// reserveSVGEmbedded charges an SVG's embedded rasters to the decode budget
// beside its canvas, refusing when together they exceed what one source may
// cost. Call it after the canvas is reserved; release frees them all.
func reserveSVGEmbedded(budget *decodeBudget, canvas bimg.ImageSize, embedded []bimg.ImageSize) (release func(), err error) {
	total := int64(canvas.Width) * int64(canvas.Height)
	for _, size := range embedded {
		total += int64(size.Width) * int64(size.Height)
	}
	if total > min(int64(maxSourcePixels), budget.pixels) {
		return nil, svgRefusal("embeds images larger than this server accepts")
	}
	releases := make([]func(), 0, len(embedded))
	release = func() {
		for _, r := range releases {
			r()
		}
	}
	for _, size := range embedded {
		r, err := budget.reserve(size)
		if err != nil {
			release()
			return nil, err
		}
		releases = append(releases, r)
	}
	return release, nil
}
