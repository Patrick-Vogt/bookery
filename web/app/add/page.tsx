"use client";
import { useCallback, useEffect, useState } from "react";
import { useStore } from "@/components/Store";
import { api, message } from "@/lib/api";

type Upload = { name: string; state: string };
type Import = { running: boolean; total: number; done: number; results: { file: string; status: string; error?: string }[] };

export default function AddBooks() {
  const { user, status, say } = useStore();
  const [uploads, setUploads] = useState<Upload[]>([]);
  const [uploading, setUploading] = useState(false);
  const [over, setOver] = useState(false);
  const [job, setJob] = useState<Import | null>(null);
  const canImport = user.role === "admin" && status.folderImport;

  const poll = useCallback(async () => {
    try {
      setJob(await api<Import>("GET", "/import"));
    } catch (e) {
      say(message(e));
    }
  }, [say]);

  useEffect(() => {
    if (canImport) poll();
  }, [canImport, poll]);

  useEffect(() => {
    if (!job?.running) return;
    const timer = setTimeout(poll, 1000);
    return () => clearTimeout(timer);
  }, [job, poll]);

  // One at a time: each file reports its own result.
  async function upload(files: File[]) {
    if (uploading || !files.length) return;
    setUploading(true);
    setUploads(files.map((f) => ({ name: f.name, state: "Waiting" })));
    const mark = (index: number, state: string) => setUploads((all) => all.map((u, i) => (i === index ? { ...u, state } : u)));
    for (const [i, file] of files.entries()) {
      mark(i, "Adding");
      const body = new FormData();
      body.append("file", file);
      try {
        // A large batch never triggers paid AI requests.
        await api("POST", files.length <= 5 ? "/books?synopsis=auto" : "/books", body);
        mark(i, "Added");
      } catch (e) {
        mark(i, message(e));
      }
    }
    setUploading(false);
  }

  return (
    <section className="page">
      <h1>Add books</h1>
      <div
        className={over ? "drop over" : "drop"}
        onDragOver={(e) => { e.preventDefault(); setOver(true); }}
        onDragLeave={() => setOver(false)}
        onDrop={(e) => { e.preventDefault(); setOver(false); upload([...e.dataTransfer.files]); }}
      >
        <p>Drop books here. Accepted: {status.formats.map((f) => f.slice(1).toUpperCase()).join(", ")}</p>
        <label className="btn primary choose">
          {uploading ? "Adding books" : "Choose files"}
          <input
            type="file"
            multiple
            disabled={uploading}
            accept={status.formats.join(",")}
            onChange={(e) => { upload([...(e.target.files ?? [])]); e.target.value = ""; }}
          />
        </label>
      </div>
      <ul className="people" aria-live="polite">
        {uploads.map((u, i) => (
          <li key={i}><div>{u.name}<small>{u.state}</small></div></li>
        ))}
      </ul>

      {canImport && (
        <>
          <h2>Server folder</h2>
          <p className="hint">Adds every book in the import folder. The files stay where they are.</p>
          <div className="actions">
            <button
              className="btn"
              disabled={job?.running}
              onClick={async () => {
                try {
                  setJob(await api<Import>("POST", "/import"));
                } catch (e) {
                  say(message(e));
                }
              }}
            >
              {job?.running ? "Importing" : "Import from server folder"}
            </button>
          </div>
          {job && (job.running || job.results.length > 0) && (
            <>
              <progress max={job.total || 1} value={job.done} />
              <p>
                {job.done} of {job.total} checked.{" "}
                {job.results.filter((r) => r.status === "added").length} added,{" "}
                {job.results.filter((r) => r.status === "duplicate").length} already in the library.
              </p>
              <ul className="people">
                {job.results.filter((r) => r.status === "failed").map((r) => (
                  <li key={r.file}><div>{r.file}<small>{r.error}</small></div></li>
                ))}
              </ul>
            </>
          )}
        </>
      )}
    </section>
  );
}
