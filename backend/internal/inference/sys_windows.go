//go:build windows

package inference

import "syscall"

// processGroupAttr configures the child to run in its own process
// group (Windows job-equivalent). On Windows we set
// CREATE_NEW_PROCESS_GROUP so that Ctrl+Break can be sent to the
// child without affecting the parent.
func processGroupAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{CreationFlags: 0x00000200} // CREATE_NEW_PROCESS_GROUP
}
