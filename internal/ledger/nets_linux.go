package ledger

import (
	"net"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

// Since Android 11 net.Interfaces fails in an app: the system denies the netlink request under it (golang/go#40569).
func init() {
	if runtime.GOOS == "android" {
		ipv4Nets = ioctlNets
	}
}

// ifreq is the kernel's struct ifreq: an interface's name and a union, here an IPv4 address.
type ifreq struct {
	name [syscall.IFNAMSIZ]byte
	addr syscall.RawSockaddrInet4
	_    [2*unsafe.Sizeof(uintptr(0)) - 8]byte // the union is as long as its longest member, struct ifmap
}

// ioctlNets is interfaceNets by the older requests that Android still allows an app. Built on Linux too, for its test.
func ioctlNets() ([]*net.IPNet, error) {
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_DGRAM|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		return nil, os.NewSyscallError("socket", err)
	}
	defer syscall.Close(fd)
	ioctl := func(request uintptr, arg unsafe.Pointer) error {
		if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, uintptr(fd), request, uintptr(arg)); errno != 0 {
			return os.NewSyscallError("ioctl", errno)
		}
		return nil
	}
	var addrs []ifreq
	for room := 32; ; room *= 2 { // the kernel fills what fits and does not say that there was more
		addrs = make([]ifreq, room)
		size := int32(unsafe.Sizeof(ifreq{}))
		conf := struct {
			len int32
			req *ifreq
		}{int32(room) * size, &addrs[0]}
		if err := ioctl(syscall.SIOCGIFCONF, unsafe.Pointer(&conf)); err != nil {
			return nil, err
		}
		if n := int(conf.len / size); n < room {
			addrs = addrs[:n]
			break
		}
	}
	var out []*net.IPNet
	for _, a := range addrs {
		flags, mask := a, a
		if ioctl(syscall.SIOCGIFFLAGS, unsafe.Pointer(&flags)) != nil || ioctl(syscall.SIOCGIFNETMASK, unsafe.Pointer(&mask)) != nil {
			continue // gone since the list was made
		}
		f := *(*uint16)(unsafe.Pointer(&flags.addr))
		if f&syscall.IFF_UP == 0 || f&syscall.IFF_BROADCAST == 0 || f&syscall.IFF_LOOPBACK != 0 {
			continue
		}
		out = append(out, &net.IPNet{IP: a.addr.Addr[:], Mask: mask.addr.Addr[:]})
	}
	return out, nil
}
