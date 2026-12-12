//go:build !windows && !darwin

package files

// diskName is the name the entry name of the folder dir has on disk. Here a
// name found is the one on disk: the file system tells case apart.
func diskName(_, name string) (string, error) { return name, nil }
