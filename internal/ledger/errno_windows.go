package ledger

import "syscall"

// Go's syscall.ECONNREFUSED and the like are made up on Windows, which answers with these numbers.
var (
	diskFull    = []syscall.Errno{39, 112}             // ERROR_HANDLE_DISK_FULL, ERROR_DISK_FULL
	noAccess    = []syscall.Errno{5, 19}               // ERROR_ACCESS_DENIED, ERROR_WRITE_PROTECT
	refused     = []syscall.Errno{10061}               // WSAECONNREFUSED
	unreachable = []syscall.Errno{10051, 10060, 10065} // WSAENETUNREACH, WSAETIMEDOUT, WSAEHOSTUNREACH
	portTaken   = []syscall.Errno{10048}               // WSAEADDRINUSE
	portDenied  = []syscall.Errno{10013}               // WSAEACCES, as for a port Hyper-V has reserved
)
