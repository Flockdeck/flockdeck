// 16 by 16, no fill, drawn in the text colour with a 1.5 stroke.
const paths = {
  files: "M2 3.5h4l1.5 2H14v7H2z",
  sessions: "M8 8a2.7 2.7 0 1 0 0-5.4A2.7 2.7 0 0 0 8 8zM2.5 14c0-5.500 11-5.500 11 0",
  changes: "M8 2v6M5 5h6M5 12h6",
  trees: "M4.5 2v12M4.500 6c0 3 7 1 7 5M11.500 2v4",
  team: "M8 2.500v4M3.500 13.500v-4h9v4M8 6.500v3",
  structure: "M3 3h10M6 8h7M6 13h7M3.500 3v10h2M3.500 8h2",
  terminal: "M2 3h12v10H2zM4 6l2 2-2 2M8 10.500h4",
  todo: "M3 3h10v10H3zM5.500 8l2 2 3-4",
  bookmarks: "M4.500 2.500h7v11L8 11l-3.500 2.500z",
  problems: "M8 2.500l6 11H2zM8 6.500v3.500M8 11.500v.500",
  tests: "M4.500 3v10l8.500-5z",
  debug: "M5 6h6v4.500a3 3 0 0 1-6 0zM8 6V3.500M3 8h2M11 8h2M3 12h2.500M10.500 12H13",
  search: "M7 3a4 4 0 1 0 0 8 4 4 0 0 0 0-8zM10 10l3.500 3.500",
  pin: "M6 2h4v5l2 2.500H4L6 7zM8 9.500V14",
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

// The Flockdeck mark: five agents flying in formation, the one at the point in
// cyan. The same geometry as public/icon.svg, without its tile. Drawn 22 px
// tall.
const flock = [[9, 5.5], [16, 10.75], [16, 21.25], [9, 26.5]];

export function Logo() {
  return (
    <svg class="logo" width="17" height="22" viewBox="5.2 1.7 21.6 28.6" aria-hidden="true">
      {flock.map(([cx, cy]) => (
        <circle key={cy} cx={cx} cy={cy} r="3.3" fill="#93A1A9" />
      ))}
      <circle cx="23" cy="16" r="3.3" fill="#4FD1DB" />
    </svg>
  );
}
