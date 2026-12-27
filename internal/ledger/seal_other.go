//go:build !windows

package ledger

// Android keeps the app's files from other apps by itself.
// shortcut: on Linux the family code, and for QuietDays the LAN key of the one it replaced, stay in meta in the clear like the ledger itself; seal them with a key from the Secret Service before sync leaves the LAN.
var protect, unprotect func([]byte) ([]byte, error)
