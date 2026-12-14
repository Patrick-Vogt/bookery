package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Patrick-Vogt/bookery/server/internal/account"
	"github.com/Patrick-Vogt/bookery/server/internal/database"
	"github.com/Patrick-Vogt/bookery/server/internal/delivery"
	"github.com/Patrick-Vogt/bookery/server/internal/httpapi"
	"github.com/Patrick-Vogt/bookery/server/internal/library"
	"github.com/Patrick-Vogt/bookery/server/internal/mail"
	"github.com/Patrick-Vogt/bookery/server/internal/settings"
	"github.com/Patrick-Vogt/bookery/server/internal/synopsis"
)

type testOptions struct {
	importDir string
	send      delivery.Transport
	providers synopsis.Client
}

type testApp struct {
	t        *testing.T
	url      string
	dataDir  string
	importer *library.Importer
}

// newTestApp wires the real services together on a temporary database.
func newTestApp(t *testing.T, options testOptions) testApp {
	t.Helper()
	dataDir := t.TempDir()
	db, err := database.Open(filepath.Join(dataDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	books, err := library.New(db, dataDir)
	if err != nil {
		t.Fatal(err)
	}
	if options.send == nil {
		options.send = func(context.Context, mail.Config, mail.Message) error { return nil }
	}
	store := settings.NewStore(db)
	importer := library.NewImporter(books, options.importDir)
	api := httpapi.New(context.Background(), httpapi.Services{
		Accounts: account.NewService(db),
		Library:  books,
		Importer: importer,
		Delivery: delivery.NewService(db, books, store, options.send),
		Synopses: synopsis.NewService(options.providers, store, books),
	}, "")
	server := httptest.NewServer(api.Handler())
	t.Cleanup(server.Close)
	return testApp{t: t, url: server.URL, dataDir: dataDir, importer: importer}
}

// client returns a browser-like client with its own cookies.
func (a testApp) client() testClient {
	jar, err := cookiejar.New(nil)
	if err != nil {
		a.t.Fatal(err)
	}
	return testClient{t: a.t, base: a.url, c: &http.Client{Jar: jar}}
}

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
