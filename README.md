# Bookery

Your own book library in the browser. Look through your books on a tablet and send
them to your Kindle with one tap. It runs on your own computer or server.

## What it does

- **Library:** all your books with their covers, with search and filters
- **Send to Kindle:** one tap, sent by email
- **Add books:** drag and drop, or import a whole folder at once
- **Formats:** EPUB and PDF. MOBI, AZW, AZW3 and FB2 are converted to EPUB
- **Several people:** everyone shares the books, but has their own Kindle and read list
- **AI synopses (optional):** write a short description with Anthropic or OpenAI

## Get started

You need [Docker](https://www.docker.com/products/docker-desktop/).

**1. Download Bookery**

```bash
git clone https://github.com/Patrick-Vogt/bookery.git
```

```bash
cd bookery
```

**2. Start it**

```bash
docker compose up -d --build
```

The first start takes a few minutes.

**3. Open it**

Go to [http://localhost:8080](http://localhost:8080). From a tablet in the same
network, use your computer's address instead, for example
`http://192.168.1.20:8080`.

Bookery asks you to create the admin account and then to set up email.

## Set up Send to Kindle

1. **Find your Kindle address.** On Amazon, open *Manage Your Content and Devices*,
   then *Preferences*, then *Personal Document Settings*. It ends in `@kindle.com`.
2. **Allow your sender address.** On the same page, add the email address Bookery
   sends from to the *Approved Personal Document E-mail List*. Without this,
   nothing arrives.
3. **Enter your email account** in Bookery under *Settings*. You find the server
   name and port in your email provider's help pages. Many providers want an
   "app password" instead of your normal one.
4. Press **Save and send test**.

Very large books may not go through: Amazon accepts up to 50 MB, and many email
providers less (Gmail: 25 MB).

## Add your books

- **A few books:** open *Add books* and drop the files in.
- **A whole collection:** copy the files into the `import` folder next to this file,
  then press *Import from server folder* (admin only). Your files are not changed.

The same book is never added twice.

## Add more people

Open *People*, press *Add person*, choose a password and tell it to them.

| | Member | Admin |
| --- | :---: | :---: |
| Browse, upload, edit and send books | yes | yes |
| Delete books | | yes |
| Import a folder | | yes |
| Manage people, email and AI | | yes |

## AI synopses (optional)

1. Under *Settings*, *AI synopses*, choose Anthropic or OpenAI.
2. Paste your API key and press *Load models*. The list comes straight from the
   provider, so it is always current.
3. Pick a model and save.

Every book now has a **Write synopsis** button. You can also let Bookery write one
automatically when you upload a book that has no description. This never happens
during a folder import or when you add more than five files at once, so a large
collection does not run up a bill.

Good to know:

- The provider charges you for every synopsis.
- Only the title, author, series and language are sent, never the book.
- AI can be wrong, especially about lesser known books. The model is told to say
  when it doesn't know a book, and then nothing is changed.

## Your own domain

Bookery uses a single address for everything. Point your reverse proxy at port
8080. With [Caddy](https://caddyserver.com), which also takes care of HTTPS:

```
books.example.com {
    reverse_proxy localhost:8080
}
```

Other proxies must pass on the `Host` header, set `X-Forwarded-Proto`, and allow
uploads of up to 200 MB.

Without HTTPS, passwords travel unencrypted. Use HTTPS before making Bookery
reachable from the internet.

## Backup and update

Your books and accounts live in a Docker volume, not in this folder.

Make a backup (stops Bookery for a moment):

```bash
docker compose stop && docker compose cp bookery:/data ./backup && docker compose start
```

The backup contains your email password and API key, so keep it somewhere safe.

Update to a newer version:

```bash
git pull && docker compose up -d --build
```

## Settings file

Bookery works without any settings file. To change the port, the import folder or
the download size, copy the sample and edit it:

```bash
cp .env.example .env
```

| Setting | Default | Meaning |
| --- | --- | --- |
| `BOOKERY_PORT` | `8080` | port in your browser |
| `BOOKERY_IMPORT_FOLDER` | `./import` | folder for bulk import |
| `WITH_CALIBRE` | `1` | `1` converts MOBI, AZW, AZW3 and FB2 (about 1.4 GB), `0` is EPUB and PDF only (about 170 MB) |

Then run `docker compose up -d --build` again.

## For developers

The server is written in Go with SQLite (`server/`), the dashboard in Next.js
(`web/`). The dashboard is built into static files that the Go server delivers.

The server code:

| Folder in `server/` | What it does |
| --- | --- |
| `cmd/bookery` | starts the program and connects the parts |
| `internal/library` | books, covers, conversion, folder import, search |
| `internal/account` | people, passwords, sign-in |
| `internal/delivery` | sending to Kindle and the history |
| `internal/synopsis` | AI synopses |
| `internal/httpapi` | the web API, which only translates requests |
| `internal/epub`, `internal/mail` | reading EPUB files, sending email |
| `internal/database`, `internal/settings`, `internal/config` | storage and startup settings |

Run the server and the dashboard in two terminals:

```bash
cd server && make run
```

```bash
cd web && npm install && npm run dev
```

Then open http://localhost:3000. Run the tests with `cd server && make check`.

| Variable | Default | Meaning |
| --- | --- | --- |
| `BOOKERY_ADDR` | `:8080` | listen address |
| `BOOKERY_DATA_DIR` | `data` | database, books, covers |
| `BOOKERY_IMPORT_DIR` | empty | folder for bulk import |
| `BOOKERY_WEB_DIR` | `../web/out` | built dashboard |

Don't put the data folder in Google Drive, Dropbox or similar: syncing a running
database can damage it.

Passwords of Bookery accounts are stored hashed. The email password and AI key
have to be readable by the server, so they are stored unencrypted in the database.

## License

[MIT](LICENSE)
