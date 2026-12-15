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

/**
 * For a read asked again before its last answer comes, whose answer replaces
 * what is shown. Answers can come out of order: a patched one is checked
 * before it is used, and a streamed one is read through first. ask(key)
 * numbers a read of key and returns take(), which says whether its answer is
 * newer than the last one taken for key, and takes it if so. An event that
 * replaces what is shown is taken the same way, as ask(key)(). forget(key)
 * drops what is kept for key.
 */
export function ordered<K = void>() {
  let asked = 0;
  const taken = new Map<K, number>();
  return {
    ask(key: K) {
      const mine = ++asked;
      return () => {
        if (mine < (taken.get(key) ?? 0)) return false;
        taken.set(key, mine);
        return true;
      };
    },
    forget(key: K) {
      taken.delete(key);
    },
  };
}
