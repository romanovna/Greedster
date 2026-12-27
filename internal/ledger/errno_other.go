//go:build !windows

package ledger

import "syscall"

var (
	diskFull    = []syscall.Errno{syscall.ENOSPC, syscall.EDQUOT}
	noAccess    = []syscall.Errno{syscall.EACCES, syscall.EPERM, syscall.EROFS}
	refused     = []syscall.Errno{syscall.ECONNREFUSED}
	unreachable = []syscall.Errno{syscall.ENETUNREACH, syscall.EHOSTUNREACH}
	portTaken   = []syscall.Errno{syscall.EADDRINUSE}
	portDenied  = []syscall.Errno{syscall.EACCES}
)
