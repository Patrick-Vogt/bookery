"use client";
import { useEffect, useState } from "react";
import AiForm from "@/components/AiForm";
import MailForm from "@/components/MailForm";
import { useAction, useStore } from "@/components/Store";
import { api, fields, message } from "@/lib/api";

type Send = { title: string; recipient: string; error: string; sentAt: number };

export default function Settings() {
  const { user, say, refresh, setQuery } = useStore();
  const { busy, act } = useAction();
  const [sends, setSends] = useState<Send[]>([]);

  useEffect(() => {
    api<Send[]>("GET", "/sends").then(setSends, (e) => say(message(e)));
  }, [say]);

  async function save(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = e.currentTarget;
    const data = fields(form);
    const ok = await act(async () => {
      await api("PUT", "/me", data);
      await refresh();
    });
    if (ok) {
      say("Saved");
      (form.elements.namedItem("password") as HTMLInputElement).value = "";
      (form.elements.namedItem("currentPassword") as HTMLInputElement).value = "";
    }
  }

  return (
    <section className="page">
      <h1>Settings</h1>
      <h2>Your account</h2>
      <form onSubmit={save}>
        <label>Name<input name="name" required defaultValue={user.name} /></label>
        <label>Kindle address<input name="kindle" type="email" defaultValue={user.kindle} placeholder="name@kindle.com" /></label>
        <label>Current password (only to change it)<input name="currentPassword" type="password" autoComplete="current-password" /></label>
        <label>New password<input name="password" type="password" minLength={8} autoComplete="new-password" /></label>
        <div className="actions">
          <button className="btn primary" disabled={busy}>Save account</button>
          <button
            className="btn"
            type="button"
            onClick={() => act(async () => { await api("POST", "/logout"); setQuery(""); await refresh(); })}
          >
            Sign out
          </button>
        </div>
      </form>

      {user.role === "admin" && (
        <>
          <h2>Email</h2>
          <p className="hint">The sender address must be on the approved list in each person's Amazon account.</p>
          <MailForm say={say} />
          <h2>AI synopses</h2>
          <p className="hint">
            Uses your own Anthropic or OpenAI account, which bills you per synopsis. Only the title, author, series and
            language are sent. AI can get details wrong, so read what it writes.
          </p>
          <AiForm />
        </>
      )}

      <h2>Sent books</h2>
      {sends.length === 0 && <p className="empty">Nothing sent yet.</p>}
      <ul className="people">
        {sends.map((s, i) => (
          <li key={i}>
            <div>
              {s.title}
              <small>{new Date(s.sentAt * 1000).toLocaleString()} to {s.recipient}</small>
              {s.error && <small>Failed: {s.error}</small>}
            </div>
            <span>{s.error ? "Failed" : "Sent"}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}
