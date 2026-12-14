package httpapi_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Patrick-Vogt/bookery/server/internal/epubtest"
	"github.com/Patrick-Vogt/bookery/server/internal/library"
	"github.com/Patrick-Vogt/bookery/server/internal/mail"
)

func TestAPI_Library(t *testing.T) {
	importDir := t.TempDir()
	var sent []mail.Message
	app := newTestApp(t, testOptions{
		importDir: importDir,
		send: func(_ context.Context, _ mail.Config, m mail.Message) error {
			sent = append(sent, m)
			return nil
		},
	})
	client := app.client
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

	data := epubtest.Build(t, "Das Café", "Jo Writer")
	var b library.Book
	member.upload("x.epub", data, 201, &b)
	if b.Title != "Das Café" || b.Author != "Jo Writer" || b.Description != "A test" || !b.HasCover || !strings.HasPrefix(b.Color, "#c") {
		t.Fatalf("unexpected book: %+v", b)
	}
	member.upload("again.epub", data, 409, nil)
	member.upload("broken.epub", []byte("nope"), 422, nil)
	member.upload("notes.txt", []byte("nope"), 400, nil)

	var found []library.Book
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
	for name, body := range map[string][]byte{"new.epub": epubtest.Build(t, "Second", "A"), "dup.epub": data, "bad.pdf": []byte("x"), "._new.epub": []byte("x")} {
		if err := os.WriteFile(filepath.Join(importDir, name), body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	admin.json("POST", "/api/import", "", 202, nil)
	app.importer.Wait()
	var st library.ImportStatus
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
	if _, err := os.Stat(app.dataDir + "/books/1"); !os.IsNotExist(err) {
		t.Errorf("files of a deleted book remain: %v", err)
	}
	admin.json("DELETE", "/api/users/2", "", 204, nil)
	member.json("GET", "/api/books", "", 401, nil)

	// a browser on another site must not be able to act for the user
	req, _ := http.NewRequest("POST", app.url+"/api/logout", nil)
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
