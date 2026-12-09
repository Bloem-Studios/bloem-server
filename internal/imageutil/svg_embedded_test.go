//go:build !silo_node

package imageutil

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"strings"
	"testing"
)

// zeroGrayPNG builds an all-black 8-bit grayscale PNG of any size without
// holding its raster: rows of zeros compress to almost nothing.
func zeroGrayPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	out.WriteString("\x89PNG\r\n\x1a\n")
	chunk := func(kind string, data []byte) {
		_ = binary.Write(&out, binary.BigEndian, uint32(len(data)))
		out.WriteString(kind)
		out.Write(data)
		crc := crc32.NewIEEE()
		crc.Write([]byte(kind))
		crc.Write(data)
		_ = binary.Write(&out, binary.BigEndian, crc.Sum32())
	}
	header := make([]byte, 13)
	binary.BigEndian.PutUint32(header[0:], uint32(width))
	binary.BigEndian.PutUint32(header[4:], uint32(height))
	header[8] = 8 // bit depth; color type 0 (gray)
	chunk("IHDR", header)
	var compressed bytes.Buffer
	z, _ := zlib.NewWriterLevel(&compressed, zlib.BestSpeed)
	row := make([]byte, width+1)
	for range height {
		if _, err := z.Write(row); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	chunk("IDAT", compressed.Bytes())
	chunk("IEND", nil)
	return out.Bytes()
}

func svgWithImage(href string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" width="1" height="1">` +
		`<image width="1" height="1" xlink:href="` + href + `"/></svg>`
}

// A 1x1 SVG embedding a raster larger than any source this server accepts
// must be refused before librsvg decodes it at its own size.
func TestRasterizeRefusesSVGEmbeddingAnOversizedRaster(t *testing.T) {
	big := "data:image/png;base64," + base64.StdEncoding.EncodeToString(zeroGrayPNG(t, 10240, 10240))
	for name, svg := range map[string]string{
		"href": svgWithImage(big),
		// The same URL spelled through a character reference.
		"charref": svgWithImage("&#100;ata:" + strings.TrimPrefix(big, "data:")),
	} {
		t.Run(name, func(t *testing.T) {
			_, err := RasterizeWithin([]byte(svg), 64)
			if !errors.Is(err, ErrInvalidImage) || !strings.Contains(err.Error(), "larger than") {
				t.Fatalf("RasterizeWithin = %v, want the embedded raster refused for its size", err)
			}
		})
	}
}

// An entity that spells the URL is expanded as librsvg expands it.
func TestSVGEmbeddedRastersCountsEntityURLs(t *testing.T) {
	small := "data:image/png;base64," + base64.StdEncoding.EncodeToString(zeroGrayPNG(t, 300, 200))
	svg := `<!DOCTYPE svg [<!ENTITY img "` + small + `">]>` + svgWithImage("&img;")
	sizes, err := svgEmbeddedRasters([]byte(svg))
	if err != nil || len(sizes) != 1 || sizes[0].Width != 300 || sizes[0].Height != 200 {
		t.Fatalf("svgEmbeddedRasters = %v, %v; want one 300x200 raster", sizes, err)
	}
}

func TestRasterizeDrawsSVGWithASmallEmbeddedRaster(t *testing.T) {
	small := "data:image/png;base64," + base64.StdEncoding.EncodeToString(zeroGrayPNG(t, 64, 64))
	out, err := RasterizeWithin([]byte(svgWithImage(small)), 64)
	if err != nil {
		t.Fatalf("RasterizeWithin: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("no output")
	}
}

func TestSVGEmbeddedRastersRefusesUncountedResources(t *testing.T) {
	nested := "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
	const head = `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink">`
	for name, svg := range map[string]string{
		"nested svg image":   svgWithImage(nested),
		"use of a document":  head + `<use xlink:href="data:image/svg+xml,%3Csvg/%3E#a"/></svg>`,
		"paint server url":   head + `<rect fill="url(data:image/svg+xml,x#p)"/></svg>`,
		"style element":      head + `<style>rect{fill:url("da	ta:image/svg+xml,x#p")}</style></svg>`,
		"css escape":         head + `<style>rect{fill:url(d\61ta:x)}</style></svg>`,
		"stylesheet pi":      `<?xml-stylesheet href="data:text/css,x"?>` + head + `</svg>`,
		"markup entity":      `<!DOCTYPE svg [<!ENTITY e "<image/>">]>` + head + `&e;</svg>`,
		"external entity":    `<!DOCTYPE svg [<!ENTITY e SYSTEM "file:///etc/hostname">]>` + head + `&e;</svg>`,
		"parameter entity":   `<!DOCTYPE svg [<!ENTITY % e "x">]>` + head + `</svg>`,
		"undeclared entity":  head + `&e;</svg>`,
		"unreadable base64":  svgWithImage("data:image/png;base64,!!!!"),
		"gif raster":         svgWithImage("data:image/gif;base64,R0lGODlhAQABAAAAACwAAAAAAQABAAA="),
		"compressed":         "\x1f\x8b\x08\x00",
		"utf-16 declaration": `<?xml version="1.0" encoding="UTF-16"?>` + head + `</svg>`,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := svgEmbeddedRasters([]byte(svg)); !errors.Is(err, ErrInvalidImage) {
				t.Fatalf("svgEmbeddedRasters = %v, want ErrInvalidImage", err)
			}
		})
	}
}

func TestSVGEmbeddedRastersAcceptsOrdinaryLogos(t *testing.T) {
	for name, svg := range map[string]string{
		"tmdb logo": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 53.921 24"><rect width="53.921" height="24" fill="#f64312"/></svg>`,
		"exporter entities": `<?xml version="1.0" encoding="iso-8859-1"?><!DOCTYPE svg PUBLIC "-//W3C//DTD SVG 1.1//EN" "http://www.w3.org/Graphics/SVG/1.1/DTD/svg11.dtd" [` +
			`<!ENTITY ns_svg "http://www.w3.org/2000/svg">]><svg xmlns="&ns_svg;"><defs><linearGradient id="g"/></defs>` +
			`<style>.a{fill:url(#g)}</style><use href="#r"/><rect id="r" class="a" width="1" height="1"/></svg>`,
		"external href": svgWithImage("logo.png"),
	} {
		t.Run(name, func(t *testing.T) {
			sizes, err := svgEmbeddedRasters([]byte(svg))
			if err != nil || len(sizes) != 0 {
				t.Fatalf("svgEmbeddedRasters = %v, %v", sizes, err)
			}
		})
	}
}
