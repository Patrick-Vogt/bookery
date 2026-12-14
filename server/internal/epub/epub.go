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

// Metadata is what an EPUB says about itself. Cover is nil if it has none.
type Metadata struct {
	Title       string
	Author      string
	Series      string
	SeriesIndex float64
	Language    string
	Description string
	Cover       []byte
}

// Limits on uncompressed sizes, so a crafted archive cannot exhaust memory.
const (
	maxXMLBytes   = 5 << 20
	maxCoverBytes = 20 << 20
)

type container struct {
	Rootfiles []struct {
		Path string `xml:"full-path,attr"`
	} `xml:"rootfiles>rootfile"`
}

// manifestItem is one file listed in the package document.
type manifestItem struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	Type       string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}

// packageDocument is the OPF file that describes the book.
type packageDocument struct {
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
	Manifest []manifestItem `xml:"manifest>item"`
	Spine    []struct {
		IDRef string `xml:"idref,attr"`
	} `xml:"spine>itemref"`
}

// Read parses the EPUB at path.
func Read(path string) (Metadata, error) {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return Metadata{}, fmt.Errorf("not a valid EPUB: %w", err)
	}
	defer archive.Close()

	files := make(map[string]*zip.File, len(archive.File))
	for _, file := range archive.File {
		files[file.Name] = file
	}

	documentPath, document, err := readPackage(files)
	if err != nil {
		return Metadata{}, err
	}
	metadata, coverID := document.describe()
	metadata.Cover = readCover(files, documentPath, document, coverID)
	return metadata, nil
}

// readPackage follows the container file to the package document.
func readPackage(files map[string]*zip.File) (string, packageDocument, error) {
	var index container
	var document packageDocument
	if err := decodeXML(files["META-INF/container.xml"], &index); err != nil || len(index.Rootfiles) == 0 {
		return "", document, errors.New("not a valid EPUB: no package file listed")
	}
	documentPath := index.Rootfiles[0].Path
	if err := decodeXML(files[documentPath], &document); err != nil {
		return "", document, fmt.Errorf("not a valid EPUB: %w", err)
	}
	return documentPath, document, nil
}

// describe returns the text details and the manifest id of an EPUB 2 cover.
func (d packageDocument) describe() (Metadata, string) {
	metadata := Metadata{
		Title:       firstNonEmpty(d.Metadata.Titles),
		Author:      firstNonEmpty(d.Metadata.Creators),
		Language:    firstNonEmpty(d.Metadata.Languages),
		Description: plainText(firstNonEmpty(d.Metadata.Descriptions)),
	}
	var coverID string
	// Series information comes from Calibre's tags or from EPUB 3 collections.
	for _, meta := range d.Metadata.Metas {
		switch {
		case meta.Name == "cover":
			coverID = meta.Content
		case meta.Name == "calibre:series":
			metadata.Series = strings.TrimSpace(meta.Content)
		case meta.Name == "calibre:series_index":
			metadata.SeriesIndex = parseNumber(meta.Content)
		case meta.Property == "belongs-to-collection" && metadata.Series == "":
			metadata.Series = strings.TrimSpace(meta.Value)
		case meta.Property == "group-position" && metadata.SeriesIndex == 0:
			metadata.SeriesIndex = parseNumber(meta.Value)
		}
	}
	return metadata, coverID
}

// parseNumber returns 0 for anything that isn't a number.
func parseNumber(text string) float64 {
	number, err := strconv.ParseFloat(strings.TrimSpace(text), 64)
	if err != nil {
		return 0
	}
	return number
}

// readCover returns nil if there is no usable cover. A broken or missing cover
// should not stop the book from being added.
func readCover(files map[string]*zip.File, documentPath string, document packageDocument, coverID string) []byte {
	if item, found := findCover(document.Manifest, coverID); found {
		if file := files[resolve(documentPath, item.Href)]; file != nil {
			if cover, err := readFile(file, maxCoverBytes); err == nil {
				return cover
			}
		}
	}
	if len(document.Spine) == 0 {
		return nil
	}
	// Some books only show the cover on their first page.
	for _, item := range document.Manifest {
		if item.ID == document.Spine[0].IDRef {
			return firstImage(files, resolve(documentPath, item.Href))
		}
	}
	return nil
}

// resolve turns a link inside the file at basePath into an archive path.
func resolve(basePath, href string) string {
	href, _, _ = strings.Cut(href, "#")
	if unescaped, err := url.PathUnescape(href); err == nil {
		href = unescaped
	}
	return path.Join(path.Dir(basePath), href)
}

// firstImage returns the first image shown by the page at pagePath.
func firstImage(files map[string]*zip.File, pagePath string) []byte {
	pageFile := files[pagePath]
	if pageFile == nil {
		return nil
	}
	page, err := readFile(pageFile, maxXMLBytes)
	if err != nil {
		return nil
	}
	tokens := html.NewTokenizer(bytes.NewReader(page))
	for tokens.Next() != html.ErrorToken {
		tag := tokens.Token()
		for _, attribute := range tag.Attr {
			// <img src> or the <image href> inside an SVG wrapper
			isImageSource := tag.Data == "img" && attribute.Key == "src"
			isSVGSource := tag.Data == "image" && (attribute.Key == "href" || attribute.Key == "xlink:href")
			if !isImageSource && !isSVGSource {
				continue
			}
			if file := files[resolve(pagePath, attribute.Val)]; file != nil {
				picture, err := readFile(file, maxCoverBytes)
				if err != nil {
					return nil
				}
				return picture
			}
		}
	}
	return nil
}

// findCover tries the EPUB 3 marker, then the EPUB 2 one, then guesses by name.
func findCover(items []manifestItem, coverID string) (manifestItem, bool) {
	matchers := []func(manifestItem) bool{
		func(item manifestItem) bool { return strings.Contains(" "+item.Properties+" ", " cover-image ") },
		func(item manifestItem) bool { return coverID != "" && item.ID == coverID },
		func(item manifestItem) bool { return strings.Contains(strings.ToLower(item.ID+" "+item.Href), "cover") },
	}
	for _, matches := range matchers {
		for _, item := range items {
			if strings.HasPrefix(item.Type, "image/") && matches(item) {
				return item, true
			}
		}
	}
	return manifestItem{}, false
}

// readFile reads an archive entry, refusing anything over limit bytes.
func readFile(file *zip.File, limit int64) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	content, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err == nil && int64(len(content)) > limit {
		err = fmt.Errorf("%s is too large", file.Name)
	}
	return content, err
}

func decodeXML(file *zip.File, target any) error {
	if file == nil {
		return errors.New("file missing from archive")
	}
	reader, err := file.Open()
	if err != nil {
		return err
	}
	defer reader.Close()

	decoder := xml.NewDecoder(io.LimitReader(reader, maxXMLBytes))
	decoder.CharsetReader = charset.NewReaderLabel
	decoder.Strict = false // real books are often slightly invalid
	return decoder.Decode(target)
}

func firstNonEmpty(values []string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// plainText strips the HTML that descriptions often carry.
func plainText(markup string) string {
	tokens := html.NewTokenizer(strings.NewReader(markup))
	var text strings.Builder
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			return strings.Join(strings.Fields(text.String()), " ")
		case html.TextToken:
			text.Write(tokens.Text())
		default:
			text.WriteByte(' ')
		}
	}
}
