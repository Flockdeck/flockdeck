// 16 by 16, no fill, drawn in the text colour with a 1.5 stroke.
const paths = {
  files: "M2 3.5h4l1.5 2H14v7H2z",
  sessions: "M8 8a2.7 2.7 0 1 0 0-5.4A2.7 2.7 0 0 0 8 8zM2.5 14c0-5.500 11-5.500 11 0",
  changes: "M8 2v6M5 5h6M5 12h6",
  trees: "M4.5 2v12M4.500 6c0 3 7 1 7 5M11.500 2v4",
  team: "M8 2.500v4M3.500 13.500v-4h9v4M8 6.500v3",
  terminal: "M2 3h12v10H2zM4 6l2 2-2 2M8 10.500h4",
  settings: "M8 5.500a2.500 2.500 0 1 0 0 5 2.500 2.500 0 0 0 0-5zM8 1.500v2M8 12.500v2M1.500 8h2M12.500 8h2",
};

export type IconName = keyof typeof paths;

export function Icon({ name }: { name: IconName }) {
  return (
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
      <path d={paths[name]} />
    </svg>
  );
}

export function Logo() {
  return (
    <svg width="24" height="14" viewBox="0 0 24 14" aria-hidden="true">
      <path d="M4 10C11 10 11 4 19 4" fill="none" stroke="var(--bl)" stroke-width="2.5" />
      <circle cx="4" cy="10" r="2.6" fill="var(--bl)" />
      <circle cx="19" cy="4" r="2.6" fill="var(--y)" />
    </svg>
  );
}
