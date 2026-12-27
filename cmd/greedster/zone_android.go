package main

// #include <time.h>
import "C"

import (
	"sync/atomic"
	"time"
	"unsafe"

	"greedster/internal/ledger"
)

// Go cannot tell the zone on Android; fyne asks libc for it, but only at the start.
func init() {
	ledger.RereadZone = func() {
		var at C.time_t
		var tm C.struct_tm
		C.time(&at)
		C.tzset() // localtime_r alone may go by the zone it read before
		C.localtime_r(&at, &tm)
		if _, was := time.Now().Zone(); was != int(tm.tm_gmtoff) {
			zone := time.FixedZone(C.GoString(tm.tm_zone), int(tm.tm_gmtoff))
			// Atomic: syncs under way read time.Local, and must find the zone behind it whole.
			atomic.StorePointer((*unsafe.Pointer)(unsafe.Pointer(&time.Local)), unsafe.Pointer(zone))
		}
	}
}
