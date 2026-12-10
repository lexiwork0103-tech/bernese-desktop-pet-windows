package main

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"math/rand"
	"runtime"
	"syscall"
	"time"
	"unsafe"
)

//go:embed Assets/*.png
var assets embed.FS

var user = syscall.NewLazyDLL("user32.dll")
var gdi = syscall.NewLazyDLL("gdi32.dll")
var kernel = syscall.NewLazyDLL("kernel32.dll")
var shell = syscall.NewLazyDLL("shell32.dll")
var procedures = map[*syscall.LazyDLL]map[string]*syscall.LazyProc{}

//go:uintptrescapes
func call(lib *syscall.LazyDLL, name string, args ...uintptr) uintptr {
	methods := procedures[lib]
	if methods == nil {
		methods = map[string]*syscall.LazyProc{}
		procedures[lib] = methods
	}
	proc := methods[name]
	if proc == nil {
		proc = lib.NewProc(name)
		methods[name] = proc
	}
	result, _, _ := proc.Call(args...)
	return result
}

//go:uintptrescapes
func u(name string, args ...uintptr) uintptr { return call(user, name, args...) }
func utf(s string) *uint16                   { v, _ := syscall.UTF16PtrFromString(s); return v }

type point struct{ x, y int32 }
type rect struct{ left, top, right, bottom int32 }
type wndClass struct {
	size, style                        uint32
	proc                               uintptr
	extraClass, extraWindow            int32
	instance, icon, cursor, background uintptr
	menu, name                         *uint16
	smallIcon                          uintptr
}
type message struct {
	hwnd    uintptr
	id      uint32
	wp, lp  uintptr
	time    uint32
	at      point
	private uint32
}
type bitmapInfo struct {
	size               uint32
	w, h               int32
	planes, bits       uint16
	compression, bytes uint32
	x, y               int32
	used, important    uint32
}
type trayData struct {
	size                uint32
	hwnd                uintptr
	id, flags, callback uint32
	icon                uintptr
	tip                 [128]uint16
	state, stateMask    uint32
	info                [256]uint16
	version             uint32
	title               [64]uint16
	infoFlags           uint32
	guid                [16]byte
	balloon             uintptr
}
type monitorInfo struct {
	size          uint32
	monitor, work rect
	flags         uint32
}
type surface struct {
	hwnd, dc, bitmap, previous uintptr
	pixels                     unsafe.Pointer
	width, height              int32
	pos                        point
}

const petSize = 152
const trayMessage = 0x8001

var pet, bowl surface
var instance uintptr
var icon trayData
var loaded = map[string]*image.RGBA{}
var petCanvas = image.NewRGBA(image.Rect(0, 0, petSize, petSize))
var className = utf("BerneseDesktopPet")
var festive, paused, hidden, foodVisible bool
var pressed, dragged, bowlDrag bool
var pressedButton int
var pressAt, pressOrigin, foodOffset point
var mouse, previousMouse point
var lastActive, idleSince, actionSince, actionUntil, lastTick time.Time
var action string
var direction float64 = -1
var walkTarget float64
var travel, remainder, tailPhase, tailEnergy, dragAngle float64
var gazeX, gazeY float64
var perch uintptr
var perchFraction float64
var nextPerchCheck time.Time
var swipeAt point
var swipeTime time.Time
var swipeDirection, reversals int
var swipeZone string
var clickButton int
var clickDeadline time.Time
var clickPoint point

func load(name string) *image.RGBA {
	if v, ok := loaded[name]; ok {
		return v
	}
	f, err := assets.Open("Assets/" + name + ".png")
	if err != nil {
		return nil
	}
	defer f.Close()
	i, err := png.Decode(f)
	if err != nil {
		return nil
	}
	sprite := image.NewRGBA(i.Bounds())
	draw.Draw(sprite, sprite.Bounds(), i, i.Bounds().Min, draw.Src)
	loaded[name] = sprite
	return sprite
}
func frame(name string, index int) *image.RGBA { return load(fmt.Sprintf("%s-%d", name, index)) }
func cursor() (p point)                        { u("GetCursorPos", uintptr(unsafe.Pointer(&p))); return }
func within(p point, r rect) bool {
	return p.x >= r.left && p.x < r.right && p.y >= r.top && p.y < r.bottom
}
func distance(a, b point) float64 { return math.Hypot(float64(a.x-b.x), float64(a.y-b.y)) }
func bounds(s surface) rect       { return rect{s.pos.x, s.pos.y, s.pos.x + s.width, s.pos.y + s.height} }
func workArea(s surface) rect {
	r := bounds(s)
	monitor := u("MonitorFromRect", uintptr(unsafe.Pointer(&r)), 2)
	info := monitorInfo{size: uint32(unsafe.Sizeof(monitorInfo{}))}
	if u("GetMonitorInfoW", monitor, uintptr(unsafe.Pointer(&info))) != 0 {
		return info.work
	}
	u("SystemParametersInfoW", 48, 0, uintptr(unsafe.Pointer(&r)), 0)
	return r
}

func makeSurface(w, h int32) surface {
	s := surface{width: w, height: h}
	s.hwnd = u("CreateWindowExW", 0x08080088, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(utf("桌面伯恩山"))), 0x80000000, 0, 0, uintptr(w), uintptr(h), 0, 0, instance, 0)
	s.dc = call(gdi, "CreateCompatibleDC", 0)
	bi := bitmapInfo{size: 40, w: w, h: -h, planes: 1, bits: 32}
	s.bitmap = call(gdi, "CreateDIBSection", s.dc, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&s.pixels)), 0, 0)
	s.previous = call(gdi, "SelectObject", s.dc, s.bitmap)
	return s
}
func (s surface) free() {
	call(gdi, "SelectObject", s.dc, s.previous)
	call(gdi, "DeleteObject", s.bitmap)
	call(gdi, "DeleteDC", s.dc)
	u("DestroyWindow", s.hwnd)
}
func (s surface) display(canvas *image.RGBA) {
	if s.pixels == nil {
		return
	}
	dst := unsafe.Slice((*byte)(s.pixels), len(canvas.Pix))
	for i := 0; i < len(dst); i += 4 {
		dst[i], dst[i+1], dst[i+2], dst[i+3] = canvas.Pix[i+2], canvas.Pix[i+1], canvas.Pix[i], canvas.Pix[i+3]
	}
	size, zero := point{s.width, s.height}, point{}
	blend := uint32(0x01ff0000)
	u("UpdateLayeredWindow", s.hwnd, 0, uintptr(unsafe.Pointer(&s.pos)), uintptr(unsafe.Pointer(&size)), s.dc, uintptr(unsafe.Pointer(&zero)), 0, uintptr(unsafe.Pointer(&blend)), 2)
}
func paint(dst, src *image.RGBA, x, y, w, h, px, py, angle float64) {
	if src == nil {
		return
	}
	b := src.Bounds()
	c, s := math.Cos(angle), math.Sin(angle)
	for j := 0; j < dst.Rect.Dy(); j++ {
		for i := 0; i < dst.Rect.Dx(); i++ {
			dx, dy := float64(i)+0.5-px, float64(j)+0.5-py
			tx, ty := (px+c*dx+s*dy-x)/w, (py-s*dx+c*dy-y)/h
			if tx < 0 || tx >= 1 || ty < 0 || ty >= 1 {
				continue
			}
			sx, sy := b.Min.X+int(tx*float64(b.Dx())), b.Min.Y+int(ty*float64(b.Dy()))
			offset := src.PixOffset(sx, sy)
			alpha := int(src.Pix[offset+3])
			if alpha == 0 {
				continue
			}
			k := dst.PixOffset(i, j)
			for channel := 0; channel < 4; channel++ {
				dst.Pix[k+channel] = src.Pix[offset+channel] + uint8((int(dst.Pix[k+channel])*(255-alpha)+127)/255)
			}
		}
	}
}
func reset(now time.Time) {
	r := workArea(pet)
	pet.pos = point{max32(r.left, r.right-petSize-22), max32(r.top, r.bottom-petSize+7)}
	stopBall(now)
	perch = 0
	action = ""
	travel = 0
	remainder = 0
	lastActive = now
	idleSince = now
	clickButton = 0
}
func begin(name string, now time.Time, duration time.Duration) {
	action = name
	actionSince = now
	actionUntil = now.Add(duration)
	travel = 0
	remainder = 0
}
func step(speed, dt float64, target float64, r rect) bool {
	remainder += speed * dt
	x := float64(pet.pos.x)
	dx := target - x
	if math.Abs(dx) < 1 {
		return false
	}
	n := math.Min(math.Abs(dx), math.Floor(remainder))
	if n < 1 {
		return true
	}
	remainder -= n
	next := math.Max(float64(r.left), math.Min(float64(r.right-petSize), x+math.Copysign(n, dx)))
	if next == x {
		return false
	}
	pet.pos.x = int32(next)
	travel += math.Abs(next - x)
	direction = math.Copysign(1, dx)
	return true
}
func chooseRunTarget(r rect) float64 {
	x := float64(pet.pos.x)
	if x <= float64(r.left)+2 {
		direction = 1
	}
	if x >= float64(r.right-petSize)-2 {
		direction = -1
	}
	return math.Max(float64(r.left), math.Min(float64(r.right-petSize), x+direction*float64(110+rand.Intn(176))))
}

func render(now time.Time) {
	canvas := petCanvas
	clear(canvas.Pix)
	var body, tail, expression *image.RGBA
	var pivotX, pivotY float64
	x, y, w, h := 2.0, 3.0, float64(petSize-4), float64(petSize-6)
	pose, index := "idle", int(tailPhase*12)%12
	mirror, baked, wag := false, false, false
	var eyes []hatPoint
	tailIndex := int(tailPhase*8) % 8
	elapsed := now.Sub(actionSince).Seconds()
	switch action {
	case "walk", "auto":
		pose, index, mirror = "walk", int(travel/22*12)%12, direction > 0
		eyes = []hatPoint{{.240, .317}, {.375, .341}}
	case "run":
		pose, index, mirror = "run", int(travel/68*6)%6, direction > 0
	case "nudge", "kick", "return-ball":
		pose, index, mirror = action, ballFrame, ballFacesRight
	case "wiggle":
		ms := int(elapsed*1000) % 630
		index = ms / 70 * 3
		if ms%70 >= 40 {
			index += 2
		} else if ms%70 >= 20 {
			index++
		}
		pose, baked = "wiggle", true
		if festive {
			pose = "wiggle-santa"
		}
	case "belly":
		pose, index = "belly", int(elapsed*20)%16
		tail, pivotX, pivotY, wag = load("belly-tail"), 337.0/424, 327.0/424, true
	case "sleep":
		pose, index = "sleep", int(elapsed*8)%24
	case "eat":
		pose, index = "chew", int(elapsed*15)%8
		tail = frame("chew-tail", tailIndex)
		if tailEnergy > .5 {
			tail, pivotX, pivotY, wag = frame("chew-tail", 0), 326.0/424, 342.0/424, true
		}
		offset := []float64{0, 1, 3, 5, 6, 5, 3, 1}[index] / 424
		eyes = []hatPoint{{.372, .670 + offset}, {.530, .670 + offset}}
	case "lift":
		pose, index = "carried", 0
	case "happy":
		pose = "happy"
		body, tail = load("pendulum-happy-body"), load("pendulum-happy-tail")
		pivotX, pivotY, wag = 288.0/424, 348.0/424, true
	default:
		if perch != 0 {
			x, y, w, h = 0, petSize/3.0, petSize, petSize*2/3.0
			pose, index = "perch-wag", tailIndex
			if tailEnergy > .5 {
				pose = "pendulum-perch"
			}
			switch {
			case action == "perch-happy":
				expression = load("perch-smile")
			case now.Sub(lastActive) >= time.Minute:
				expression = load("perch-sad")
			default:
				eyes = []hatPoint{{.208, .322}, {.326, .347}}
			}
		} else {
			if tailEnergy > .5 {
				body, tail = load("pendulum-idle-body"), load("pendulum-idle-tail")
				pivotX, pivotY, wag = 288.0/424, 348.0/424, true
			}
			switch {
			case action == "yawn":
				expression = load("idle-yawn")
			case now.Sub(lastActive) >= time.Minute:
				expression = load("idle-sad")
			default:
				eyes = []hatPoint{{.376, .373}, {.515, .373}}
			}
		}
	}
	if body == nil {
		body = frame(pose, index)
	}
	angle := 0.0
	if wag {
		angle = -(math.Sin(tailPhase*2*math.Pi)*22 + 6) * math.Pi / 180
	}
	paint(canvas, tail, x, y, w, h, x+w*pivotX, y+h*pivotY, angle)
	paint(canvas, body, x, y, w, h, 0, 0, 0)
	paint(canvas, expression, x, y, w, h, 0, 0, 0)
	for _, eye := range eyes {
		dx := gazeX
		if mirror {
			dx = -dx
		}
		eyePupil(canvas, x+w*eye.x, y+h*eye.y, dx, gazeY)
	}
	if style, ok := hats[pose]; festive && !baked && ok {
		anchor := style.anchors[min(index, len(style.anchors)-1)]
		name, brimX, brimY := "santa-hat", .40, .79
		if pose == "chew" {
			name, brimX, brimY = "santa-hat-eating", .43, .93
		}
		sprite := load(name)
		width := w * style.width
		if pose == "return-ball" && index == 2 {
			width = w * 26 / 120
		}
		height := width * float64(sprite.Bounds().Dy()) / float64(sprite.Bounds().Dx())
		cx, cy := x+w*anchor.x, y+h*anchor.y
		paint(canvas, sprite, cx-width*brimX, cy-height*brimY, width, height, cx, cy, style.degrees*math.Pi/180)
	}
	if mirror {
		for y := 0; y < petSize; y++ {
			for x := 0; x < petSize/2; x++ {
				a, b := canvas.PixOffset(x, y), canvas.PixOffset(petSize-1-x, y)
				for k := 0; k < 4; k++ {
					canvas.Pix[a+k], canvas.Pix[b+k] = canvas.Pix[b+k], canvas.Pix[a+k]
				}
			}
		}
	}
	if pose == "sleep" {
		drawSleep(canvas, elapsed)
	}
	if pose == "carried" && dragAngle != 0 {
		clear(swingCanvas.Pix)
		paint(swingCanvas, canvas, 0, 0, petSize, petSize, x+w*.474, y+h*.20, dragAngle)
		canvas = swingCanvas
	}
	pet.display(canvas)
}

var swingCanvas = image.NewRGBA(image.Rect(0, 0, petSize, petSize))

func eyePupil(c *image.RGBA, x, y, dx, dy float64) {
	for j := int(y) - 4; j <= int(y)+4; j++ {
		for i := int(x) - 4; i <= int(x)+4; i++ {
			px, py := float64(i)+.5-x, float64(j)+.5-y
			if px*px/(3.2*3.2)+py*py/(3.7*3.7) > 1 {
				continue
			}
			shade := color.RGBA{235, 212, 189, 255}
			ix, iy := px-dx*1.75, py-dy*1.65
			if ix*ix/7+iy*iy/10 < 1 {
				shade = color.RGBA{69, 38, 23, 255}
			}
			if ix*ix/2.4+iy*iy/5.3 < 1 {
				shade = color.RGBA{33, 19, 14, 255}
			}
			if math.Hypot(ix+1.0, iy+1.15) < .8 {
				shade = color.RGBA{255, 255, 255, 255}
			}
			c.SetRGBA(i, j, shade)
		}
	}
}

func drawSleep(canvas *image.RGBA, elapsed float64) {
	for i := 0; i < 3; i++ {
		phase := math.Mod((elapsed+float64(i)*.52)/1.75, 1)
		alpha := uint8(min(1.0, phase*7, (1-phase)*5) * 230)
		x, y := int(petSize*.28-phase*19), int(petSize*.50-phase*29)
		width := int(7 + phase*5)
		ink := color.NRGBA{125, 92, 173, alpha}
		for j := 0; j <= width; j++ {
			for k := 0; k < 2; k++ {
				canvas.Set(x+j, y+k, ink)
				canvas.Set(x+width-j, y+j+k, ink)
				canvas.Set(x+j, y+width+k, ink)
			}
		}
	}
}

var perchProbe point
var perchMatch uintptr
var perchRect rect
var dwm = syscall.NewLazyDLL("dwmapi.dll")

func windowClass(h uintptr) string {
	var name [64]uint16
	u("GetClassNameW", h, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	return syscall.UTF16ToString(name[:])
}

func windowRect(h uintptr) (r rect, ok bool) {
	if u("IsWindowVisible", h) == 0 || u("IsIconic", h) != 0 {
		return r, false
	}
	var cloaked uint32
	if call(dwm, "DwmGetWindowAttribute", h, 14, uintptr(unsafe.Pointer(&cloaked)), 4) == 0 && cloaked != 0 {
		return r, false
	}
	if call(dwm, "DwmGetWindowAttribute", h, 9, uintptr(unsafe.Pointer(&r)), unsafe.Sizeof(r)) == 0 {
		return r, true
	}
	ok = u("GetWindowRect", h, uintptr(unsafe.Pointer(&r))) != 0
	return
}

var perchCallback = syscall.NewCallback(func(h, _ uintptr) uintptr {
	if h == pet.hwnd || h == bowl.hwnd || h == ball.hwnd || u("GetWindow", h, 4) != 0 {
		return 1
	}
	class := windowClass(h)
	taskbar := class == "Shell_TrayWnd" || class == "Shell_SecondaryTrayWnd"
	if class == "Progman" || class == "WorkerW" {
		return 1
	}
	if !taskbar && u("GetWindowTextLengthW", h) == 0 {
		return 1
	}
	r, ok := windowRect(h)
	p := perchProbe
	if ok && r.right-r.left >= petSize && (taskbar || r.bottom-r.top >= 90) &&
		p.x >= r.left && p.x < r.right && math.Abs(float64(p.y-r.top)) <= 36 {
		perchMatch, perchRect = h, r
		return 0
	}
	return 1
})

func findPerch(p point) (uintptr, rect) {
	perchProbe, perchMatch = p, 0
	u("EnumWindows", perchCallback, 0)
	return perchMatch, perchRect
}

func perchPosition(r rect) {
	center := r.left + int32(float64(r.right-r.left)*perchFraction)
	pet.pos.x = max32(r.left, min32(r.right-petSize, center-petSize/2))
	pet.pos.y = r.top - 108
}
func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}
func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func detectSwipe(local point, now time.Time) {
	zone := ""
	switch {
	case perch != 0 && local.x >= 12 && local.x <= 67 && local.y >= 54 && local.y <= 89:
		zone = "head"
	case perch == 0 && action != "belly" && local.x >= 25 && local.x <= 115 && local.y >= 20 && local.y <= 61:
		zone = "head"
	case perch == 0 && local.x >= 35 && local.x <= 120 && local.y >= 76 && local.y <= 126:
		zone = "belly"
	}
	if zone == "" {
		swipeZone = ""
		return
	}
	if zone != swipeZone || now.Sub(swipeTime) > 850*time.Millisecond || math.Abs(float64(local.y-swipeAt.y)) > 16 {
		swipeZone, swipeAt, swipeTime, swipeDirection, reversals = zone, local, now, 0, 0
		return
	}
	dx := local.x - swipeAt.x
	if dx > -13 && dx < 13 {
		return
	}
	sign := 1
	if dx < 0 {
		sign = -1
	}
	if swipeDirection != 0 && sign != swipeDirection {
		reversals++
	}
	swipeAt, swipeDirection = local, sign
	if reversals < 2 {
		return
	}
	lastActive, idleSince = now, now
	swipeZone = ""
	if zone == "belly" {
		if action == "belly" {
			actionUntil = now.Add(2800 * time.Millisecond)
		} else {
			begin("belly", now, 2800*time.Millisecond)
		}
	} else if perch != 0 {
		begin("perch-happy", now, 1350*time.Millisecond)
	} else {
		begin("happy", now, 1350*time.Millisecond)
	}
}

func tick(now time.Time) {
	dt := math.Min(now.Sub(lastTick).Seconds(), .07)
	lastTick = now
	if hidden {
		return
	}
	mouse = cursor()
	mouseMoved := mouse != previousMouse
	mouseDX := mouse.x - previousMouse.x
	previousMouse = mouse
	if play.mode != noBall && !pressed {
		updateBall(now, dt)
		render(now)
		return
	}
	if perch != 0 && !pressed && !now.Before(nextPerchCheck) {
		nextPerchCheck = now.Add(120 * time.Millisecond)
		if r, ok := windowRect(perch); ok && r.right-r.left >= petSize {
			perchPosition(r)
		} else {
			perch = 0
			action = ""
			idleSince = now
			clampPet()
		}
	}
	if clickButton != 0 && !pressed && !now.Before(clickDeadline) {
		button := clickButton
		clickButton = 0
		click(button, false, now)
	}
	local := point{mouse.x - pet.pos.x, mouse.y - pet.pos.y}
	centerY := 54
	if perch != 0 {
		centerY = 85
	}
	dx, dy := float64(local.x-petSize/2), float64(local.y-int32(centerY))
	dist := math.Hypot(dx, dy)
	near := dist < 120
	targetX, targetY := 0.0, 0.0
	if near {
		scale := math.Max(26, dist)
		targetX, targetY = dx/scale, dy/scale
	}
	ease := 1 - math.Pow(.58, dt*30)
	gazeX += (targetX - gazeX) * ease
	gazeY += (targetY - gazeY) * ease
	if pressed {
		if u("GetAsyncKeyState", uintptr(pressedButton))&0x8000 == 0 {
			up := uint32(0x0202)
			if pressedButton == 2 {
				up = 0x0205
			}
			windowProc(pet.hwnd, up, 0, 0)
		} else if pressedButton == 1 && !dragged && distance(mouse, pressAt) >= 4 {
			clickButton = 0
			lastActive = now
			perch = 0
			begin("lift", now, 0)
			dragged = true
		}
	}
	if bowlDrag {
		bowl.pos = point{mouse.x - foodOffset.x, mouse.y - foodOffset.y}
		drawFood()
		if u("GetAsyncKeyState", 1)&0x8000 == 0 {
			windowProc(bowl.hwnd, 0x0202, 0, 0)
		}
	}
	if pressed && dragged {
		pet.pos = point{pressOrigin.x + mouse.x - pressAt.x, pressOrigin.y + mouse.y - pressAt.y}
		if dt > 0 {
			target := max(-.23, min(.23, float64(mouseDX)/dt*.00046))
			dragAngle += (target - dragAngle) * (1 - math.Exp(-dt*19))
		}
	}
	energy := 0.0
	if near || action == "belly" || action == "happy" || action == "perch-happy" || pressed {
		energy = 1
	}
	tailEnergy += (energy - tailEnergy) * min(1, dt*14)
	tailPhase = math.Mod(tailPhase+dt*(.57+1.85*tailEnergy), 1)
	if near && action == "sleep" {
		action = ""
		idleSince, lastActive = now, now
	}
	if near && (mouseMoved || pressed) && action != "walk" && action != "run" {
		lastActive = now
	}
	if action != "" && action != "auto" && action != "lift" && !now.Before(actionUntil) {
		action = ""
		idleSince = now
	}
	if !pressed && (action == "" || action == "auto" || action == "yawn" || action == "happy" || action == "perch-happy" || action == "belly") {
		if near {
			idleSince = now
			if action == "auto" || action == "yawn" && mouseMoved {
				action = ""
			}
		}
		if mouseMoved {
			detectSwipe(local, now)
		}
	}
	r := workArea(pet)
	if !pressed && perch == 0 && action == "" && !near && now.Sub(idleSince) >= 15*time.Second {
		switch choice := rand.Intn(3); {
		case choice == 0:
			begin("sleep", now, 12*time.Second)
		case paused || choice == 1:
			begin("yawn", now, 1250*time.Millisecond)
		default:
			begin("auto", now, 0)
			walkTarget = float64(r.left)
			if pet.pos.x-r.left < r.right-petSize-pet.pos.x {
				walkTarget = float64(r.right - petSize)
			}
		}
	}
	if !pressed {
		switch action {
		case "auto", "walk":
			speed := 48.0
			if action == "walk" {
				speed = 76
			}
			if !step(speed, dt, walkTarget, r) {
				action = ""
				idleSince = now
			}
		case "run":
			if !step(245, dt, walkTarget, r) {
				direction = -direction
				walkTarget = chooseRunTarget(r)
			}
		}
	}
	render(now)
}
func click(button int, double bool, now time.Time) {
	lastActive, idleSince = now, now
	perch = 0
	r := workArea(pet)
	direction = -1
	if button == 2 {
		direction = 1
	}
	if !double {
		begin("walk", now, 1800*time.Millisecond)
		walkTarget = float64(r.left)
		if direction > 0 {
			walkTarget = float64(r.right - petSize)
		}
	} else if button == 1 {
		begin("wiggle", now, 1260*time.Millisecond)
	} else {
		begin("run", now, 5*time.Second)
		walkTarget = chooseRunTarget(r)
	}
}

func showFood() {
	stopBall(time.Now())
	if hidden {
		hidden = false
		u("ShowWindow", pet.hwnd, 4)
	}
	p := cursor()
	bowl.pos = p
	r := workArea(bowl)
	bowl.pos = point{max32(r.left, min32(r.right-bowl.width, p.x+14)), max32(r.top, min32(r.bottom-bowl.height, p.y+14))}
	foodVisible = true
	drawFood()
	u("ShowWindow", bowl.hwnd, 4)
}
func drawFood() {
	cv := image.NewRGBA(image.Rect(0, 0, int(bowl.width), int(bowl.height)))
	paint(cv, load("food-bowl"), 2, 2, float64(bowl.width-4), float64(bowl.height-4), 0, 0, 0)
	bowl.display(cv)
}
func hideFood() { foodVisible = false; bowlDrag = false; u("ShowWindow", bowl.hwnd, 0) }
func trayMenu() {
	menu := u("CreatePopupMenu")
	if menu == 0 {
		return
	}
	defer u("DestroyMenu", menu)
	hatFlag, pauseFlag := uintptr(0), uintptr(0)
	if festive {
		hatFlag = 8
	}
	if paused {
		pauseFlag = 8
	}
	visibility := "隐藏小狗"
	if hidden {
		visibility = "显示小狗"
	}
	for _, item := range []struct {
		id, flag uintptr
		title    string
	}{
		{1, 0, "喂狗粮"}, {7, 0, "自己玩球（1 分钟）"}, {8, 0, "和小狗玩球（30 秒）"}, {9, 0, "结束玩球"}, {2, hatFlag, "圣诞帽"}, {3, pauseFlag, "暂停自动散步"}, {4, 0, visibility}, {5, 0, "回到屏幕右下角"}, {6, 0, "退出桌面伯恩山"},
	} {
		u("AppendMenuW", menu, item.flag, item.id, uintptr(unsafe.Pointer(utf(item.title))))
	}
	p := cursor()
	u("SetForegroundWindow", pet.hwnd)
	switch u("TrackPopupMenu", menu, 0x102, uintptr(p.x), uintptr(p.y), 0, pet.hwnd, 0) {
	case 1:
		showFood()
	case 7:
		startBall(soloBall, time.Now())
	case 8:
		startBall(playerBall, time.Now())
	case 9:
		stopBall(time.Now())
	case 2:
		festive = !festive
	case 3:
		paused = !paused
		if paused && action == "auto" {
			action = ""
			idleSince = time.Now()
		}
	case 4:
		hidden = !hidden
		if hidden {
			u("ShowWindow", pet.hwnd, 0)
			hideFood()
			stopBall(time.Now())
		} else {
			idleSince = time.Now()
			u("ShowWindow", pet.hwnd, 4)
		}
	case 5:
		reset(time.Now())
		hideFood()
	case 6:
		u("PostQuitMessage", 0)
	}
	u("PostMessageW", pet.hwnd, 0, 0, 0)
}

func windowProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	now := time.Now()
	switch msg {
	case 0x0010:
		u("PostQuitMessage", 0)
		return 0
	case 0x0113:
		if hwnd == pet.hwnd {
			tick(now)
		}
		return 0
	case trayMessage:
		if lp == 0x0205 || lp == 0x0202 {
			trayMenu()
		}
		return 0
	case 0x0084: // Keep transparent parts of the pet from intercepting other windows.
		if hwnd == pet.hwnd && !pressed && !within(cursor(), interactiveBounds()) {
			return ^uintptr(0)
		}
	case 0x007E:
		if hwnd == pet.hwnd {
			reset(now)
			hideFood()
		}
	case 0x0201, 0x0204:
		if hwnd == ball.hwnd {
			if msg == 0x0201 {
				throwBall(now)
			}
			return 0
		}
		p := cursor()
		if hwnd == bowl.hwnd && foodVisible && msg == 0x0201 {
			foodOffset = point{p.x - bowl.pos.x, p.y - bowl.pos.y}
			bowlDrag = true
			u("SetCapture", hwnd)
			return 0
		}
		if hwnd == pet.hwnd && !pressed {
			stopBall(now)
			dragAngle = 0
			pressed = true
			pressedButton = 1
			if msg == 0x0204 {
				pressedButton = 2
			}
			dragged = false
			pressAt = p
			pressOrigin = pet.pos
			u("SetCapture", hwnd)
		}
		return 0
	case 0x0200:
		p := cursor()
		if hwnd == bowl.hwnd && bowlDrag {
			bowl.pos = point{p.x - foodOffset.x, p.y - foodOffset.y}
			drawFood()
		} else if hwnd == pet.hwnd && pressed && wp&1 != 0 && (dragged || distance(p, pressAt) >= 4) {
			if !dragged {
				clickButton = 0
				lastActive = now
				perch = 0
				begin("lift", now, 0)
			}
			dragged = true
		}
		return 0
	case 0x0202, 0x0205:
		p := cursor()
		if hwnd == bowl.hwnd && bowlDrag {
			bowlDrag = false
			u("ReleaseCapture")
			if within(p, interactiveBounds()) {
				hideFood()
				perch = 0
				clickButton = 0
				lastActive = now
				begin("eat", now, 2400*time.Millisecond)
			}
			return 0
		}
		if hwnd == pet.hwnd && pressed && (msg == 0x0202 && pressedButton == 1 || msg == 0x0205 && pressedButton == 2) {
			pressed = false
			u("ReleaseCapture")
			if dragged {
				dragged = false
				action = ""
				idleSince = now
				pet.pos = point{pressOrigin.x + p.x - pressAt.x, pressOrigin.y + p.y - pressAt.y}
				probe := point{pet.pos.x + petSize/2, pet.pos.y + 108}
				h, r := findPerch(probe)
				if h == 0 {
					h, r = findPerch(p)
				}
				if h != 0 {
					perch = h
					perchFraction = float64(probe.x-r.left) / float64(r.right-r.left)
					perchPosition(r)
				} else {
					clampPet()
				}
			} else if distance(p, pressAt) < 5 {
				button := 1
				if msg == 0x0205 {
					button = 2
				}
				if clickButton == button && !now.After(clickDeadline) && distance(p, clickPoint) < 9 {
					clickButton = 0
					click(button, true, now)
				} else {
					if clickButton != 0 {
						click(clickButton, false, now)
					}
					clickButton = button
					clickPoint = p
					clickDeadline = now.Add(time.Duration(u("GetDoubleClickTime")) * time.Millisecond)
				}
			}
		}
		return 0

	}
	return u("DefWindowProcW", hwnd, uintptr(msg), wp, lp)
}
func main() {
	runtime.LockOSThread()
	if u("SetProcessDpiAwarenessContext", ^uintptr(3)) == 0 {
		u("SetProcessDPIAware")
	}
	instance = call(kernel, "GetModuleHandleW", 0)
	m, _, err := kernel.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(utf("Local\\BerneseDesktopPet"))))
	if m == 0 || err == syscall.Errno(183) {
		if m != 0 {
			call(kernel, "CloseHandle", m)
		}
		return
	}
	defer call(kernel, "CloseHandle", m)
	wc := wndClass{size: uint32(unsafe.Sizeof(wndClass{})), proc: syscall.NewCallback(windowProc),
		instance: instance, cursor: u("LoadCursorW", 0, 32512), name: className}
	if u("RegisterClassExW", uintptr(unsafe.Pointer(&wc))) == 0 {
		return
	}
	pet = makeSurface(petSize, petSize)
	defer pet.free()
	bowl = makeSurface(56, 32)
	defer bowl.free()
	ball = makeSurface(ballSize, ballSize)
	defer ball.free()
	if pet.hwnd == 0 || bowl.hwnd == 0 || pet.pixels == nil || bowl.pixels == nil || ball.hwnd == 0 || ball.pixels == nil {
		u("MessageBoxW", 0, uintptr(unsafe.Pointer(utf("无法创建桌面小狗窗口。"))), uintptr(unsafe.Pointer(utf("桌面伯恩山"))), 16)
		return
	}
	now := time.Now()
	lastTick = now
	reset(now)
	render(now)
	u("ShowWindow", pet.hwnd, 4)
	icon = trayData{size: uint32(unsafe.Sizeof(trayData{})), hwnd: pet.hwnd, id: 1, flags: 7, callback: trayMessage, icon: trayIcon()}
	tip, _ := syscall.UTF16FromString("桌面伯恩山")
	copy(icon.tip[:], tip)
	if call(shell, "Shell_NotifyIconW", 0, uintptr(unsafe.Pointer(&icon))) == 0 {
		u("MessageBoxW", 0, uintptr(unsafe.Pointer(utf("无法创建托盘菜单。"))), uintptr(unsafe.Pointer(utf("桌面伯恩山"))), 16)
		return
	}
	defer call(shell, "Shell_NotifyIconW", 2, uintptr(unsafe.Pointer(&icon)))
	if u("SetTimer", pet.hwnd, 1, 16, 0) == 0 {
		return
	}
	defer u("KillTimer", pet.hwnd, 1)
	var msg message
	for int32(u("GetMessageW", uintptr(unsafe.Pointer(&msg)), 0, 0, 0)) > 0 {
		u("TranslateMessage", uintptr(unsafe.Pointer(&msg)))
		u("DispatchMessageW", uintptr(unsafe.Pointer(&msg)))
	}
}
