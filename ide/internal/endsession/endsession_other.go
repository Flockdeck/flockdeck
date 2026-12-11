//go:build !windows

package endsession

import "time"

func watch(func(), <-chan struct{}, time.Duration) (uintptr, error) { return 0, nil }
