// Package epubtest builds small EPUB files for tests.
package epubtest

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

// Build returns a one-chapter EPUB with a red cover and the description "A test".
func Build(t testing.TB, title, author string) []byte {
	t.Helper()

	picture := image.NewRGBA(image.Rect(0, 0, 40, 60))
	red := color.RGBA{R: 200, G: 40, B: 30, A: 255}
	for x := range 40 {
		for y := range 60 {
			picture.Set(x, y, red)
		}
	}
	var cover bytes.Buffer
	if err := png.Encode(&cover, picture); err != nil {
		t.Fatal(err)
	}

	files := map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/book.opf"/></rootfiles></container>`,
		"OPS/book.opf": `<package><metadata xmlns:dc="http://purl.org/dc/elements/1.1/">
			<dc:title>` + title + `</dc:title><dc:creator>` + author + `</dc:creator>
			<dc:description>&lt;p&gt;A &lt;b&gt;test&lt;/b&gt;&lt;/p&gt;</dc:description></metadata>
			<manifest><item id="c" href="c.png" media-type="image/png" properties="cover-image"/>
			<item id="p" href="p.xhtml" media-type="application/xhtml+xml"/></manifest>
			<spine><itemref idref="p"/></spine></package>`,
		"OPS/p.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>p</title></head>
			<body><h1>Chapter</h1><p>` + title + `</p></body></html>`,
		"OPS/c.png": cover.String(),
	}

	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	for name, content := range files {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return archive.Bytes()
}
