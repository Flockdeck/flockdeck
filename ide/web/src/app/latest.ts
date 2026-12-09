/** ask() starts a request and returns whether it is still the one wanted: false once another has started, or after end(). */
export function latest() {
  let n = 0;
  return {
    ask() {
      const mine = ++n;
      return () => mine === n;
    },
    end() {
      n++;
    },
  };
}
