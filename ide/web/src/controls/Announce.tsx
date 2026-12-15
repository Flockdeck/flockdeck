// In a file of its own: the phone's first load announces, and shows no rows.
/**
 * Words only a screen reader hears, such as how many more results loaded.
 * Keep it on the page for as long as its view is, and change only its text: a
 * live region that arrives with its words already in it may not be read out.
 */
export function Announce(p: { text: string }) {
  return (
    <p class="sr" role="status">
      {p.text}
    </p>
  );
}
