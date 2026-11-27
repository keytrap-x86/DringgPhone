//go:build !(darwin && !ios) && !windows && !linux

package secrets

func mainThreadPredicate() func() bool { return nil }
