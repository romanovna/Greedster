package ledger

import (
	"errors"
	"net"
	"slices"
	"syscall"

	"github.com/mattn/go-sqlite3"
)

// DiskFull reports whether err is the disk out of room, as SQLite or the OS says.
func DiskFull(err error) bool { return errors.Is(err, sqlite3.ErrFull) || isAny(err, diskFull) }

// NoAccess reports whether the app cannot open or write a file or folder. A socket the OS refuses is no file.
func NoAccess(err error) bool {
	if _, ok := errors.AsType[*net.OpError](err); ok {
		return false
	}
	// ErrCantOpen on its own: SQLite then tries to open the file for reading only and keeps that try's code, so no room for a new file ends here too.
	return errors.Is(err, sqlite3.ErrCantOpen) || errors.Is(err, sqlite3.ErrPerm) || errors.Is(err, sqlite3.ErrReadonly) || isAny(err, noAccess)
}

// Damaged reports whether SQLite says the file is no database, or no longer a whole one.
func Damaged(err error) bool {
	return errors.Is(err, sqlite3.ErrNotADB) || errors.Is(err, sqlite3.ErrCorrupt)
}

// Refused reports whether a device answered that nothing listens on the port.
func Refused(err error) bool { return isAny(err, refused) }

// Unreachable reports whether a device did not answer at all.
func Unreachable(err error) bool {
	e, ok := errors.AsType[net.Error](err)
	return ok && e.Timeout() || isAny(err, unreachable)
}

// PortTaken reports whether another program listens on the port.
func PortTaken(err error) bool { return isAny(err, portTaken) }

// PortDenied reports whether the OS does not let the app listen on the port.
func PortDenied(err error) bool {
	op, ok := errors.AsType[*net.OpError](err)
	return ok && op.Op == "listen" && isAny(err, portDenied)
}

func isAny(err error, codes []syscall.Errno) bool {
	return slices.ContainsFunc(codes, func(c syscall.Errno) bool { return errors.Is(err, c) })
}
