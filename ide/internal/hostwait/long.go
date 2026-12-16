//go:build !shortwaits

package hostwait

import "time"

// Long is the longest of the host's own waits that a short sleep should not
// upset.
const Long = 15 * time.Second
