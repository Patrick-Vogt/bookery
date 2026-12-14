package epub

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestCover(t *testing.T) {
	const img = `<item id="i" href="img/a%20b.jpg" media-type="image/jpeg"`
	cases := map[string]struct{ metadata, manifest, spine, page string }{
		"EPUB 3 property": {manifest: img + ` properties="cover-image"/>`},
		"EPUB 2 meta":     {metadata: `<meta name="cover" content="i"/>`, manifest: img + `/>`},
		"name guess":      {manifest: `<item id="cover-img" href="img/a%20b.jpg" media-type="image/jpeg"/>`},
		"first page img":  {manifest: img + `/><item id="p" href="text/p.xhtml" media-type="application/xhtml+xml"/>`, spine: `<itemref idref="p"/>`, page: `<html><body><img src="../img/a%20b.jpg"/></body></html>`},
		"first page SVG":  {manifest: img + `/><item id="p" href="text/p.xhtml" media-type="application/xhtml+xml"/>`, spine: `<itemref idref="p"/>`, page: `<svg><image xlink:href="../img/a%20b.jpg"/></svg>`},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "b.epub")
			f, err := os.Create(file)
			if err != nil {
				t.Fatal(err)
			}
			z := zip.NewWriter(f)
			for n, body := range map[string]string{
				"META-INF/container.xml": `<container><rootfiles><rootfile full-path="O/b.opf"/></rootfiles></container>`,
				"O/b.opf":                `<package><metadata>` + c.metadata + `</metadata><manifest>` + c.manifest + `</manifest><spine>` + c.spine + `</spine></package>`,
				"O/img/a b.jpg":          "picture",
				"O/text/p.xhtml":         c.page,
			} {
				w, _ := z.Create(n)
				io.WriteString(w, body)
			}
			z.Close()
			f.Close()
			m, err := Read(file)
			if err != nil || string(m.Cover) != "picture" {
				t.Fatalf("cover %q, error %v", m.Cover, err)
			}
		})
	}
}
