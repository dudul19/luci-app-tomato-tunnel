//go:build !unix

package changeip

func tryLock() (func(), bool) { return func() {}, true }
