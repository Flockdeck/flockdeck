//go:build !darwin

package selfupdate

// exchange swaps the folders at a and b in one step. Only macOS has app
// bundles, so only macOS has one here.
var exchange func(a, b string) error
