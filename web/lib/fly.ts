// The one set piece: the cover leaves the stage and turns into e-ink on its way out.
export async function flyAway(from: HTMLElement) {
  if (matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  const r = from.getBoundingClientRect();
  const fly = from.cloneNode(true) as HTMLElement;
  fly.classList.add("flying");
  Object.assign(fly.style, { left: `${r.left}px`, top: `${r.top}px`, width: `${r.width}px`, height: `${r.height}px` });
  document.body.append(fly);
  await fly.animate(
    [
      { transform: "none", filter: "grayscale(0)", opacity: 1 },
      { transform: "translateY(-30px) scale(1.04)", filter: "grayscale(.6)", opacity: 1, offset: 0.35 },
      { transform: `translate(${innerWidth - r.left - r.width / 2}px, ${-r.top - r.height / 2}px) scale(.08) rotate(8deg)`, filter: "grayscale(1) contrast(1.3)", opacity: 0.2 },
    ],
    { duration: 900, easing: "cubic-bezier(.5,0,.2,1)" },
  ).finished;
  fly.remove();
}
