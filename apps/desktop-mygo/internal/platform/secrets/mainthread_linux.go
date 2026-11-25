//go:build linux

package secrets

import "syscall"

func mainThreadPredicate() func() bool {
	return func() bool { return syscall.Gettid() == syscall.Getpid() }
}
