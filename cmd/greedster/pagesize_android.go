package main

// Phones with 16 KB memory pages: the fyne tool passes only max-page-size, and its NDK r25 needs both. Go refuses the flag unless CGO_LDFLAGS_ALLOW names it, as packaging/Taskfile.yml does.

// #cgo LDFLAGS: -Wl,-z,common-page-size=16384
import "C"
