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
