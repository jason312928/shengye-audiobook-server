//go:build unix

package inference

import "syscall"

// processGroupAttr configures the child to run in its own process
// group so the Manager can signal the whole tree on shutdown
// without affecting the Go Controller itself.
func processGroupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{Setpgid: true}
}
