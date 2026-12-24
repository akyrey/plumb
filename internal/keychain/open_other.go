//go:build !windows

package keychain

// Open returns the store for service in the OS keychain.
func Open(service string) Store { return System{Service: service} }
