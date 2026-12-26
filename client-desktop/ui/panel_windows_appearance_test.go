//go:build windows && amd64

package ui

import "unsafe"

// Check the Win32 ABI at compile time, including during cross-compilation.
// A layout mismatch would corrupt owner-drawn controls or their paint data.
var (
	_ [64]byte = [unsafe.Sizeof(drawItemInfo{})]byte{}
	_ [24]byte = [unsafe.Offsetof(drawItemInfo{}.Control)]byte{}
	_ [32]byte = [unsafe.Offsetof(drawItemInfo{}.DC)]byte{}
	_ [40]byte = [unsafe.Offsetof(drawItemInfo{}.Rect)]byte{}
	_ [56]byte = [unsafe.Offsetof(drawItemInfo{}.ItemData)]byte{}
	_ [32]byte = [unsafe.Sizeof(measureItemInfo{})]byte{}
	_ [16]byte = [unsafe.Offsetof(measureItemInfo{}.ItemHeight)]byte{}
	_ [72]byte = [unsafe.Sizeof(paintInfo{})]byte{}
	_ [16]byte = [unsafe.Sizeof(highContrastInfo{})]byte{}
	_ [24]byte = [unsafe.Sizeof(mouseTrackingInfo{})]byte{}
	_ [8]byte  = [unsafe.Offsetof(mouseTrackingInfo{}.Window)]byte{}
)
