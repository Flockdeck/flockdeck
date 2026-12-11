//go:build !unix

package files

// openNoWait is nothing where a file in the checkout cannot be a FIFO.
const openNoWait = 0
