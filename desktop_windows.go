package main

import (
	_ "embed"
	"unsafe"
)

//go:embed tray-icon.bin
var iconResource []byte

func trayIcon() uintptr {
	h := u("CreateIconFromResourceEx", uintptr(unsafe.Pointer(&iconResource[0])), uintptr(len(iconResource)), 1, 0x30000, 32, 32, 0)
	if h == 0 {
		return u("LoadIconW", 0, 32512)
	}
	return h
}

func clampPet() {
	r := workArea(pet)
	pet.pos.x = max32(r.left, min32(r.right-petSize, pet.pos.x))
	pet.pos.y = max32(r.top, min32(r.bottom-petSize, pet.pos.y))
}

func interactiveBounds() rect {
	x, y := pet.pos.x, pet.pos.y
	if perch != 0 {
		return rect{x + 15, y + 59, x + petSize - 15, y + 108}
	}
	return rect{x + 26, y + 26, x + petSize - 26, y + petSize - 23}
}
