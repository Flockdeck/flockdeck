// Package hostwait is how long the host waits, on its own, for what a short
// sleep of the computer must not upset: the history sweep, the ref watcher's
// rescan, the permission hold's margin and the timeouts of claude's commands.
//
// A test that freezes a built host past every one of them builds it with the
// shortwaits tag, so that it waits Short and not Long. Nothing a user can set
// changes them.
package hostwait

import "time"

// Short is Long in a build with the shortwaits tag.
const Short = 5 * time.Second
