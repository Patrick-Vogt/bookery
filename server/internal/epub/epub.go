// Package epub reads metadata and the cover image from EPUB files.
package epub

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

// Meta is what an EPUB says about itself. Cover is nil if it has none.
type Meta struct {
	Title, Author, Series, Language, Description string
	SeriesIndex                                  float64
	Cover                                        []byte
}

// Limits on uncompressed sizes, so a crafted archive cannot exhaust memory.
const (
	maxXML   = 5 << 20
	maxCover = 20 << 20
)

type container struct {
	Rootfiles []struct {
		Path string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

type item struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	Type       string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

type pkg struct {
	Metadata struct {
		Titles       []string `xml:"title"`
		Creators     []string `xml:"creator"`
		Languages    []string `xml:"language"`
		Descriptions []string `xml:"description"`
		Metas        []struct {
			ID       string `xml:"id,attr"`
			Name     string `xml:"name,attr"`
			Content  string `xml:"content,attr"`
			Property string `xml:"property,attr"`
			Refines  string `xml:"refines,attr"`
			Value    string `xml:",chardata"`
		} `xml:"meta"`
	} `xml:"metadata"`
	Manifest []item `xml:"manifest>item"`
	Spine    []struct {
		IDRef string `xml:"idref,attr"`
	} `xml:"spine>itemref"`
}

// Read parses the EPUB at name.
func Read(name string) (Meta, error) {
	var m Meta
	z, err := zip.OpenReader(name)
	if err != nil {
		return m, fmt.Errorf("not a valid EPUB: %w", err)
	}
	defer z.Close()

	files := make(map[string]*zip.File, len(z.File))
	for _, f := range z.File {
		files[f.Name] = f
	}

	var c container
	if err := decode(files["META-INF/container.xml"], &c); err != nil || len(c.Rootfiles) == 0 {
		return m, errors.New("not a valid EPUB: no package file listed")
	}
	opf := c.Rootfiles[0].Path
	var p pkg
	if err := decode(files[opf], &p); err != nil {
		return m, fmt.Errorf("not a valid EPUB: %w", err)
	}

	md := p.Metadata
	m.Title = first(md.Titles)
	m.Author = first(md.Creators)
	m.Language = first(md.Languages)
	m.Description = plainText(first(md.Descriptions))

	var coverID string
	for _, meta := range md.Metas {
		switch {
		case meta.Name == "cover":
			coverID = meta.Content
		case meta.Name == "calibre:series":
			m.Series = strings.TrimSpace(meta.Content)
		case meta.Name == "calibre:series_index":
			m.SeriesIndex, _ = strconv.ParseFloat(meta.Content, 64)
		case meta.Property == "belongs-to-collection" && m.Series == "":
			m.Series = strings.TrimSpace(meta.Value)
		case meta.Property == "group-position" && m.SeriesIndex == 0:
			m.SeriesIndex, _ = strconv.ParseFloat(strings.TrimSpace(meta.Value), 64)
		}
	}

	// A broken or missing cover should not stop the book from being added.
	if it, ok := findCover(p.Manifest, coverID); ok {
		if f := files[resolve(opf, it.Href)]; f != nil {
			m.Cover, _ = read(f, maxCover)
		}
	}
	if m.Cover == nil && len(p.Spine) > 0 {
		// Some books only show the cover on their first page.
		for _, it := range p.Manifest {
			if it.ID == p.Spine[0].IDRef {
				m.Cover = firstImage(files, resolve(opf, it.Href))
			}
		}
	}
	return m, nil
}

// resolve turns a link inside the file at from into an archive path.
func resolve(from, href string) string {
	href, _, _ = strings.Cut(href, "#")
	if h, err := url.PathUnescape(href); err == nil {
		href = h
	}
	return path.Join(path.Dir(from), href)
}

// firstImage returns the first image shown by the page at name.
func firstImage(files map[string]*zip.File, name string) []byte {
	f := files[name]
	if f == nil {
		return nil
	}
	page, err := read(f, maxXML)
	if err != nil {
		return nil
	}
	z := html.NewTokenizer(bytes.NewReader(page))
	for z.Next() != html.ErrorToken {
		t := z.Token()
		for _, a := range t.Attr {
			// <img src> or the <image href> inside an SVG wrapper
			if (t.Data == "img" && a.Key == "src") || (t.Data == "image" && (a.Key == "href" || a.Key == "xlink:href")) {
				if img := files[resolve(name, a.Val)]; img != nil {
					b, _ := read(img, maxCover)
					return b
				}
			}
		}
	}
	return nil
}

// findCover tries the EPUB 3 marker, then the EPUB 2 one, then guesses by name.
func findCover(items []item, coverID string) (item, bool) {
	isImage := func(it item) bool { return strings.HasPrefix(it.Type, "image/") }
	matchers := []func(item) bool{
		func(it item) bool { return strings.Contains(" "+it.Properties+" ", " cover-image ") },
		func(it item) bool { return coverID != "" && it.ID == coverID },
		func(it item) bool { return strings.Contains(strings.ToLower(it.ID+" "+it.Href), "cover") },
	}
	for _, match := range matchers {
		for _, it := range items {
			if isImage(it) && match(it) {
				return it, true
			}
		}
	}
	return item{}, false
}

func read(f *zip.File, limit int64) ([]byte, error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("%s is too large", f.Name)
	}
	return b, err
}

func decode(f *zip.File, v any) error {
	if f == nil {
		return errors.New("file missing from archive")
	}
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer r.Close()
	d := xml.NewDecoder(io.LimitReader(r, maxXML))
	d.CharsetReader = charset.NewReaderLabel
	d.Strict = false
	return d.Decode(v)
}

func first(s []string) string {
	for _, v := range s {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// plainText strips the HTML that descriptions often carry.
func plainText(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	for {
		switch z.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(b.String()), " ")
		case html.TextToken:
			b.Write(z.Text())
		default:
			b.WriteByte(' ')
		}
	}
}
