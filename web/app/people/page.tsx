"use client";
import { useCallback, useEffect, useRef, useState } from "react";
import ConfirmButton from "@/components/ConfirmButton";
import { useAction, useStore } from "@/components/Store";
import { api, fields, message, type User } from "@/lib/api";

export default function People() {
  const { user, say, refresh } = useStore();
  const { busy, act } = useAction();
  const [users, setUsers] = useState<User[]>([]);
  // null is closed, "new" adds a person, anyone else is being edited.
  const [editing, setEditing] = useState<User | "new" | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  const isAdmin = user.role === "admin";

  const load = useCallback(async () => {
    try {
      setUsers(await api<User[]>("GET", "/users"));
    } catch (e) {
      say(message(e));
    }
  }, [say]);

  useEffect(() => {
    if (isAdmin) load();
  }, [isAdmin, load]);

  useEffect(() => {
    if (editing && !dialog.current?.open) dialog.current?.showModal();
  }, [editing]);

  // The server enforces this; hiding the page is only for tidiness.
  if (!isAdmin) return <p className="empty">Only admins can manage people.</p>;

  const person = editing === "new" ? null : editing;
  const close = () => setEditing(null);

  async function save(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const data = fields(e.currentTarget);
    const ok = await act(async () => {
      await api(person ? "PUT" : "POST", person ? `/users/${person.id}` : "/users", data);
      await load();
      if (person?.id === user.id) await refresh();
    });
    if (ok) {
      say(person ? "Saved" : `Added ${data.name}. Tell them their password.`);
      close();
    }
  }

  return (
    <section className="page">
      <h1>People</h1>
      <ul className="people">
        {users.map((u) => (
          <li key={u.id}>
            <span className="dot">{u.name[0]}</span>
            <div>
              {u.name}
              <small>{u.email}, {u.kindle ? `sends to ${u.kindle}` : "no Kindle address yet"}</small>
            </div>
            <span>{u.role === "admin" ? "Admin" : "Member"}</span>
            <button className="btn" onClick={() => setEditing(u)}>Edit</button>
          </li>
        ))}
      </ul>
      <button className="btn primary" onClick={() => setEditing("new")}>Add person</button>
      {editing && (
        <dialog ref={dialog} onClose={close}>
          <form onSubmit={save}>
            <h2>{person ? `Edit ${person.name}` : "Add person"}</h2>
            <label>Name<input name="name" required defaultValue={person?.name} /></label>
            <label>Email<input name="email" type="email" required defaultValue={person?.email} /></label>
            <label>
              {person ? "New password (leave empty to keep it)" : "Password"}
              <input name="password" type="password" minLength={8} required={!person} autoComplete="new-password" />
            </label>
            <label>Kindle address (optional)<input name="kindle" type="email" defaultValue={person?.kindle} placeholder="name@kindle.com" /></label>
            <label>
              Role
              <select name="role" defaultValue={person?.role ?? "member"}>
                <option value="member">Member</option>
                <option value="admin">Admin</option>
              </select>
            </label>
            <div className="actions">
              <button className="btn primary" disabled={busy}>{person ? "Save" : "Add person"}</button>
              <button className="btn" type="button" onClick={close}>Cancel</button>
              {person && person.id !== user.id && (
                <ConfirmButton
                  label="Remove person"
                  confirm="Remove for good?"
                  onConfirm={async () => {
                    if (await act(async () => { await api("DELETE", `/users/${person.id}`); await load(); })) close();
                  }}
                />
              )}
            </div>
          </form>
        </dialog>
      )}
    </section>
  );
}
