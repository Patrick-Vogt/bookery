"use client";
import { useEffect, useRef } from "react";
import { api, fields, type Book } from "@/lib/api";
import ConfirmButton from "./ConfirmButton";
import { bumpCover } from "./Cover";
import { useAction, useStore } from "./Store";

type Props = { book: Book; close: () => void; changed: () => Promise<void> };

export default function BookEditor({ book, close, changed }: Props) {
  const { user, say } = useStore();
  const { busy, act } = useAction();
  const dialog = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    if (!dialog.current?.open) dialog.current?.showModal();
  }, []);

  async function save(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault();
    const form = e.currentTarget;
    const { seriesIndex, ...data } = fields(form);
    delete data.cover;
    const file = (form.elements.namedItem("cover") as HTMLInputElement).files?.[0];
    const ok = await act(async () => {
      await api("PUT", `/books/${book.id}`, { ...data, seriesIndex: Number(seriesIndex) || 0 });
      if (file) {
        await api("PUT", `/books/${book.id}/cover`, file);
        bumpCover(book.id);
      }
      await changed();
    });
    if (ok) {
      say("Saved");
      close();
    }
  }

  async function remove() {
    const ok = await act(async () => {
      await api("DELETE", `/books/${book.id}`);
      await changed();
    });
    if (ok) {
      say(`Deleted “${book.title}”`);
      close();
    }
  }

  return (
    <dialog ref={dialog} onClose={close}>
      <form onSubmit={save}>
        <h2>Edit book</h2>
        <label>Title<input name="title" required defaultValue={book.title} /></label>
        <label>Author<input name="author" defaultValue={book.author} /></label>
        <label>Series<input name="series" defaultValue={book.series} /></label>
        <label>Number in series<input name="seriesIndex" type="number" step="any" min={0} defaultValue={book.seriesIndex || ""} /></label>
        <label>Language<input name="language" defaultValue={book.language} /></label>
        <label>Description<textarea name="description" rows={5} defaultValue={book.description} /></label>
        <label>New cover<input name="cover" type="file" accept="image/jpeg,image/png,image/webp,image/gif" /></label>
        <div className="actions">
          <button className="btn primary" disabled={busy}>Save</button>
          <button className="btn" type="button" onClick={close}>Cancel</button>
          {user.role === "admin" && <ConfirmButton label="Delete book" confirm="Delete for everyone?" onConfirm={remove} />}
        </div>
      </form>
    </dialog>
  );
}
