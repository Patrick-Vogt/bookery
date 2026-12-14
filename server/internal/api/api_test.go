package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bookery/internal/mail"
	"bookery/internal/store"
)

type testClient struct {
	t    *testing.T
	base string
	c    *http.Client
}

func (tc testClient) do(method, path, contentType string, body io.Reader, want int, out any) {
	tc.t.Helper()
	req, err := http.NewRequest(method, tc.base+path, body)
	if err != nil {
		tc.t.Fatal(err)
	}
	req.Header.Set("Content-Type", contentType)
	res, err := tc.c.Do(req)
	if err != nil {
		tc.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		tc.t.Fatalf("%s %s: got %d, want %d: %s", method, path, res.StatusCode, want, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			tc.t.Fatal(err)
		}
	}
}

func (tc testClient) json(method, path, body string, want int, out any) {
	tc.t.Helper()
	tc.do(method, path, "application/json", strings.NewReader(body), want, out)
}

func (tc testClient) upload(name string, data []byte, want int, out any) {
	tc.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", name)
	part.Write(data)
	mw.Close()
	tc.do("POST", "/api/books", mw.FormDataContentType(), &buf, want, out)
}

func testEPUB(t *testing.T, title, author string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 60))
	for x := range 40 {
		for y := range 60 {
			img.Set(x, y, color.RGBA{200, 40, 30, 255})
		}
	}
	var cover, buf bytes.Buffer
	if err := png.Encode(&cover, img); err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/book.opf"/></rootfiles></container>`,
		"OPS/book.opf": `<package><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:title>` + title + `</dc:title>
			<dc:creator>` + author + `</dc:creator><dc:description>&lt;p&gt;A &lt;b&gt;test&lt;/b&gt;&lt;/p&gt;</dc:description></metadata>
			<manifest><item id="c" href="c.png" media-type="image/png" properties="cover-image"/><item id="p" href="p.xhtml" media-type="application/xhtml+xml"/></manifest><spine><itemref idref="p"/></spine></package>`,
		"OPS/p.xhtml": `<html xmlns="http://www.w3.org/1999/xhtml"><head><title>p</title></head><body><h1>Chapter</h1><p>` + title + `</p></body></html>`,
		"OPS/c.png":   cover.String(),
	} {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, body)
	}
	z.Close()
	return buf.Bytes()
}

func TestLibrary(t *testing.T) {
	dir := t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	importDir := t.TempDir()
	app, err := New(context.Background(), db, Config{DataDir: dir, ImportDir: importDir})
	if err != nil {
		t.Fatal(err)
	}
	var sent []mail.Message
	app.send = func(_ context.Context, _ mail.Config, m mail.Message) error { sent = append(sent, m); return nil }
	srv := httptest.NewServer(app.Handler())
	defer srv.Close()
	client := func() testClient {
		jar, _ := cookiejar.New(nil)
		return testClient{t, srv.URL, &http.Client{Jar: jar}}
	}
	admin, member, anon := client(), client(), client()

	anon.json("GET", "/api/books", "", 401, nil)
	admin.json("POST", "/api/setup", `{"name":"Ada","email":"ada@example.test","password":"password-1","kindle":"ada@kindle.test"}`, 201, nil)
	anon.json("POST", "/api/setup", `{"name":"Eve","email":"eve@example.test","password":"password-1"}`, 409, nil)
	admin.json("POST", "/api/users", `{"name":"Bo","email":"bo@example.test","password":"password-2","role":"member"}`, 201, nil)
	admin.json("POST", "/api/users", `{"name":"Bo","email":"BO@example.test","password":"password-2","role":"member"}`, 409, nil)
	admin.json("PUT", "/api/users/1", `{"name":"Ada","email":"ada@example.test","role":"member"}`, 400, nil)
	anon.json("POST", "/api/login", `{"email":"bo@example.test","password":"wrong-pass"}`, 401, nil)
	member.json("POST", "/api/login", `{"email":"bo@example.test","password":"password-2"}`, 200, nil)
	member.json("GET", "/api/users", "", 403, nil)

	data := testEPUB(t, "Das Café", "Jo Writer")
	var b book
	member.upload("x.epub", data, 201, &b)
	if b.Title != "Das Café" || b.Author != "Jo Writer" || b.Description != "A test" || !b.HasCover || b.Color != "#c8281e" && !strings.HasPrefix(b.Color, "#c") {
		t.Fatalf("unexpected book: %+v", b)
	}
	member.upload("again.epub", data, 409, nil)
	member.upload("broken.epub", []byte("nope"), 422, nil)
	member.upload("notes.txt", []byte("nope"), 400, nil)

	var found []book
	for query, want := range map[string]int{"cafe": 1, "jo+wri": 1, "zzz": 0, "%22%29*": 0, "": 1} {
		member.json("GET", "/api/books?q="+query, "", 200, &found)
		if len(found) != want {
			t.Errorf("search %q: got %d, want %d", query, len(found), want)
		}
	}
	member.json("PUT", "/api/books/1", `{"series":"Edges"}`, 200, &b)
	if b.Series != "Edges" || b.Title != "Das Café" {
		t.Fatalf("partial update: %+v", b)
	}
	member.json("DELETE", "/api/books/1", "", 403, nil)

	// read status is per person
	member.json("PUT", "/api/books/1/read", `{"read":true}`, 200, nil)
	admin.json("GET", "/api/books?read=true", "", 200, &found)
	if len(found) != 0 {
		t.Error("another person's read status leaked")
	}

	member.json("POST", "/api/books/1/send", "", 409, nil) // no Kindle address
	admin.json("POST", "/api/books/1/send", "", 409, nil)  // no mail settings
	admin.json("PUT", "/api/settings/mail", `{"host":"smtp.test","port":587,"security":"starttls","username":"u","password":"s3cret","from":"lib@example.test"}`, 200, nil)
	var settings map[string]any
	admin.json("GET", "/api/settings/mail", "", 200, &settings)
	if settings["password"] != "" || settings["passwordSet"] != true {
		t.Fatalf("password handling: %v", settings)
	}
	admin.json("PUT", "/api/settings/mail", `{"host":"other.test","port":587,"security":"starttls","username":"u","from":"lib@example.test"}`, 400, nil)
	admin.json("POST", "/api/books/1/send", "", 200, nil)
	if len(sent) != 1 || sent[0].To != "ada@kindle.test" || sent[0].AttachmentName != "Das Café - Jo Writer.epub" {
		t.Fatalf("unexpected mail: %+v", sent)
	}

	// folder import: one new file, one duplicate, one broken, one hidden
	for name, body := range map[string][]byte{"new.epub": testEPUB(t, "Second", "A"), "dup.epub": data, "bad.pdf": []byte("x"), "._new.epub": []byte("x")} {
		if err := os.WriteFile(filepath.Join(importDir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	admin.json("POST", "/api/import", "", 202, nil)
	app.Wait()
	var st importState
	admin.json("GET", "/api/import", "", 200, &st)
	got := map[string]string{}
	for _, r := range st.Results {
		got[r.File] = r.Status
	}
	if len(got) != 3 || got["new.epub"] != "added" || got["dup.epub"] != "duplicate" || got["bad.pdf"] != "failed" {
		t.Fatalf("import: %v", got)
	}

	admin.json("DELETE", "/api/books/1", "", 204, nil)
	member.json("GET", "/api/books/1", "", 404, nil)
	if _, err := os.Stat(app.bookDir(1)); !os.IsNotExist(err) {
		t.Errorf("files of a deleted book remain: %v", err)
	}
	admin.json("DELETE", "/api/users/2", "", 204, nil)
	member.json("GET", "/api/books", "", 401, nil)

	// a browser on another site must not be able to act for the user
	req, _ := http.NewRequest("POST", srv.URL+"/api/logout", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, err := admin.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site request: got %d", res.StatusCode)
	}
}
