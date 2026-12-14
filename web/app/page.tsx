"use client";
import Link from "next/link";
import { useCallback, useEffect, useRef, useState } from "react";
import BookEditor from "@/components/BookEditor";
import ConfirmButton from "@/components/ConfirmButton";
import Cover from "@/components/Cover";
import { useAction, useStore } from "@/components/Store";
import { api, message, type Book } from "@/lib/api";
import { flyAway } from "@/lib/fly";

const readFilters = ["All", "Unread", "Read"] as const;
const size = (bytes: number) => (bytes < 1e6 ? `${Math.ceil(bytes / 1e3)} KB` : `${(bytes / 1e6).toFixed(1)} MB`);
const day = (unix: number) => new Date(unix * 1000).toLocaleDateString(undefined, { day: "numeric", month: "long" });
const unique = (values: string[]) => [...new Set(values.filter(Boolean))].sort((a, b) => a.localeCompare(b));

export default function Library() {
  const { user, status, query, setQuery, say } = useStore();
  const [writing, setWriting] = useState(0);
  const { busy, act } = useAction();
  const [books, setBooks] = useState<Book[] | null>(null);
  const [currentID, setCurrentID] = useState(0);
  const [readFilter, setReadFilter] = useState<(typeof readFilters)[number]>("All");
  const [author, setAuthor] = useState("");
  const [language, setLanguage] = useState("");
  const [sort, setSort] = useState("added");
  const [editing, setEditing] = useState<Book | null>(null);
  const hero = useRef<HTMLDivElement>(null);
  const latest = useRef(0);
  const q = query.trim();

  const load = useCallback(async () => {
    const request = ++latest.current;
    try {
      const found = await api<Book[]>("GET", `/books?${new URLSearchParams({ q, sort })}`);
      // A slow earlier search must not overwrite a newer one.
      if (request === latest.current) setBooks(found);
    } catch (e) {
      say(message(e));
    }
  }, [q, sort, say]);

  useEffect(() => {
    const timer = setTimeout(load, q ? 200 : 0);
    return () => clearTimeout(timer);
  }, [load, q]);

  const recent = [...(books ?? [])].sort((a, b) => b.addedAt - a.addedAt || b.id - a.id);
  const current = books?.find((b) => b.id === currentID) ?? recent[0];

  // The whole room takes the colour of the book on stage.
  useEffect(() => {
    if (current) document.documentElement.style.setProperty("--book", current.color);
  }, [current]);

  if (!books) return null;
  if (!books.length && !q) {
    return (
      <section className="page">
        <h1>Your library is empty</h1>
        <p className="hint">Upload your first books to see them here.</p>
        <div className="actions">
          <Link className="btn primary choose" href="/add/">Add books</Link>
        </div>
      </section>
    );
  }

  const shown = books.filter(
    (b) =>
      (readFilter === "All" || b.read === (readFilter === "Read")) &&
      (!author || b.author === author) &&
      (!language || b.language.toLowerCase() === language),
  );

  async function send(book: Book) {
    if (!user.kindle) return say("Add your Kindle address under Settings first.");
    await act(async () => {
      try {
        await api("POST", `/books/${book.id}/send`);
        if (hero.current?.firstElementChild) await flyAway(hero.current.firstElementChild as HTMLElement);
        say(`Sent “${book.title}” to ${user.kindle}`);
      } finally {
        await load();
      }
    });
  }

  async function describe(book: Book) {
    setWriting(book.id);
    try {
      await api("POST", `/books/${book.id}/synopsis`);
      await load();
      say("Synopsis written");
    } catch (e) {
      say(message(e));
    }
    setWriting(0);
  }

  function pick(book: Book) {
    setCurrentID(book.id);
    setQuery("");
    scrollTo({ top: 0, behavior: "smooth" });
  }

  const card = (b: Book) => (
    <button key={b.id} className="book" aria-pressed={b.id === current?.id} onClick={() => pick(b)}>
      <Cover book={b} />
      <strong>{b.title}</strong>
      <small>{b.author}</small>
    </button>
  );

  return (
    <section>
      {!q && current && (
        <>
          <div className="stage">
            <div className="hero" ref={hero}>
              <Cover book={current} />
            </div>
            <div>
              <h1 className={current.title.length > 40 ? "long" : undefined}>{current.title}</h1>
              <p className="byline">{current.author}</p>
              {current.series && (
                <p>
                  {current.series}
                  {current.seriesIndex > 0 && `, book ${current.seriesIndex}`}
                </p>
              )}
              <p className="blurb">{current.description}</p>
              <p className="facts">
                <span>{current.format.toUpperCase()}, {size(current.size)}</span>
                {current.language && <span>Language: {current.language}</span>}
                <span>{current.lastSentAt ? `Sent on ${day(current.lastSentAt)}` : "Not sent yet"}</span>
              </p>
              <div className="actions">
                <button className="btn primary" disabled={busy} onClick={() => send(current)}>
                  {busy ? "Sending" : current.lastSentAt ? "Send again" : "Send to Kindle"}
                </button>
                <button className="btn" onClick={() => act(async () => { await api("PUT", `/books/${current.id}/read`, { read: !current.read }); await load(); })}>
                  {current.read ? "Mark as unread" : "Mark as read"}
                </button>
                <button className="btn" onClick={() => setEditing(current)}>Edit</button>
                {status.aiEnabled &&
                  (writing ? (
                    <button className="btn" disabled>Writing synopsis</button>
                  ) : current.description ? (
                    // Replacing an existing text takes a second tap.
                    <ConfirmButton key={current.id} label="Rewrite synopsis" confirm="Replace the current text?" onConfirm={() => describe(current)} />
                  ) : (
                    <button className="btn" onClick={() => describe(current)}>Write synopsis</button>
                  ))}
              </div>
            </div>
          </div>
          <h2>Recently added</h2>
          <div className="shelf">{recent.slice(0, 12).map(card)}</div>
        </>
      )}
      <div className="bar">
        <h2>{q ? "Results" : "All books"}</h2>
        <div className="chips">
          {readFilters.map((f) => (
            <button key={f} aria-pressed={f === readFilter} onClick={() => setReadFilter(f)}>{f}</button>
          ))}
        </div>
      </div>
      <div className="selects">
        <select aria-label="Author" value={author} onChange={(e) => setAuthor(e.target.value)}>
          <option value="">Every author</option>
          {unique(books.map((b) => b.author)).map((a) => <option key={a}>{a}</option>)}
        </select>
        <select aria-label="Language" value={language} onChange={(e) => setLanguage(e.target.value)}>
          <option value="">Every language</option>
          {unique(books.map((b) => b.language.toLowerCase())).map((l) => <option key={l}>{l}</option>)}
        </select>
        <select aria-label="Sort by" value={sort} onChange={(e) => setSort(e.target.value)}>
          <option value="added">Newest first</option>
          <option value="title">By title</option>
          <option value="author">By author</option>
        </select>
      </div>
      <div className="grid">{shown.map(card)}</div>
      {shown.length === 0 && <p className="empty">No books match. Try a shorter search or clear the filters.</p>}
      {editing && <BookEditor book={editing} close={() => setEditing(null)} changed={load} />}
    </section>
  );
}
