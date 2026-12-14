import type { Book } from "@/lib/api";

// Bumped after a cover is replaced, so the browser fetches the new one.
const versions = new Map<number, number>();
export const bumpCover = (id: number) => versions.set(id, Date.now());

export default function Cover({ book }: { book: Book }) {
  if (book.hasCover) {
    return <img className="cover" loading="lazy" src={`/api/books/${book.id}/cover?v=${versions.get(book.id) ?? book.addedAt}`} alt={`Cover of ${book.title}`} />;
  }
  return (
    <div className="cover made" style={{ background: `linear-gradient(160deg, ${book.color}, color-mix(in oklab, ${book.color} 45%, #101330))` }}>
      <b>{book.title}</b>
      <span>{book.author}</span>
    </div>
  );
}
