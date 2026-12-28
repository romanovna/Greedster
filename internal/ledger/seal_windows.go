package ledger

import (
	"errors"
	"syscall"
	"unsafe"
)

// Windows opens what protect sealed for the same account alone, with keys that hang on its password (DPAPI).
var (
	protect   = dpapi("CryptProtectData")
	unprotect = dpapi("CryptUnprotectData")
)

// dpapi returns the call name of crypt32.dll as a function. Go loads that DLL from the system folder only.
func dpapi(name string) func([]byte) ([]byte, error) {
	proc := syscall.NewLazyDLL("crypt32.dll").NewProc(name)
	return func(in []byte) ([]byte, error) {
		type blob struct {
			size uint32
			data *byte
		}
		if len(in) == 0 {
			return nil, errors.New("nothing to seal or open")
		}
		var out blob
		const noWindow = 1 // CRYPTPROTECT_UI_FORBIDDEN
		ok, _, err := proc.Call(uintptr(unsafe.Pointer(&blob{uint32(len(in)), &in[0]})), 0, 0, 0, 0, noWindow, uintptr(unsafe.Pointer(&out)))
		if ok == 0 {
			return nil, err
		}
		defer syscall.LocalFree(syscall.Handle(unsafe.Pointer(out.data)))
		return append([]byte(nil), unsafe.Slice(out.data, out.size)...), nil
	}
}
