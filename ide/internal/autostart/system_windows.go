package autostart

import (
	"errors"

	"golang.org/x/sys/windows/registry"
)

// System is where this computer keeps what starts at sign-in: the current
// user's Run key, which needs no administrator.
func System() (LoginItems, error) {
	return RunKey{Key: runKeyValues{}, Approved: approvedValues{}}, nil
}

// runKeyValues opens the Run key for each call, so no handle is held.
type runKeyValues struct{}

func (runKeyValues) Get(name string) (string, bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	defer k.Close()
	v, _, err := k.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (runKeyValues) Set(name, value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}

func (runKeyValues) Delete(name string) error { return deleteValue(runPath, name) }

// deleteValue deletes the value name of the current user's key path. One that
// is not there is already deleted.
func deleteValue(path, name string) error {
	k, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(name); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// approvedValues opens Task Manager's StartupApproved\Run key for each call.
type approvedValues struct{}

func (approvedValues) Get(name string) ([]byte, bool, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, approvedPath, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	defer k.Close()
	v, _, err := k.GetBinaryValue(name)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, false, nil
	}
	return v, err == nil, err
}

func (approvedValues) Delete(name string) error { return deleteValue(approvedPath, name) }
