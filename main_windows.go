package main

import (
	"embed"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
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
	if methods == nil { methods = map[string]*syscall.LazyProc{}; procedures[lib] = methods }
	proc := methods[name]
	if proc == nil { proc = lib.NewProc(name); methods[name] = proc }
	result, _, _ := proc.Call(args...)
	return result
}
//go:uintptrescapes
func u(name string, args ...uintptr) uintptr { return call(user, name, args...) }
func utf(s string) *uint16                  { v, _ := syscall.UTF16PtrFromString(s); return v }

type point struct{ x, y int32 }
type rect struct{ left, top, right, bottom int32 }
type wndClass struct {
	size, style uint32
	proc uintptr
	extraClass, extraWindow int32
	instance, icon, cursor, background uintptr
	menu, name *uint16
	smallIcon uintptr
}
type message struct { hwnd uintptr; id uint32; wp, lp uintptr; time uint32; at point; private uint32 }
type bitmapInfo struct {
	size uint32
	w,h int32
	planes,bits uint16
	compression, bytes uint32
	x,y int32
	used, important uint32
}
type trayData struct {
	size uint32
	hwnd uintptr
	id,flags, callback uint32
	icon uintptr
	tip [128]uint16
	state, stateMask uint32
	info [256]uint16
	version uint32
	title [64]uint16
	infoFlags uint32
	guid [16]byte
	balloon uintptr
}
type monitorInfo struct { size uint32; monitor,work rect; flags uint32 }
type surface struct { hwnd, dc, bitmap, previous, pixels uintptr; width,height int32; pos point }

const petSize = 156
const trayMessage = 0x8001
var pet, bowl surface
var instance uintptr
var icon trayData
var loaded = map[string]image.Image{}
var className = utf("BerneseDesktopPetV8")
var festive, paused, hidden, foodVisible bool
var pressed, dragged, bowlDrag bool
var pressedButton int
var pressAt, pressOrigin, foodOffset point
var mouse, previousMouse point
var lastActive, idleSince, actionSince, actionUntil, lastTick time.Time
var action string
var direction float64 = -1
var walkTarget float64
var travel, remainder, tailPhase float64
var perch uintptr
var perchOffset int32
var swipeAt point
var swipeTime time.Time
var swipeDirection, reversals int
var swipeZone string
var clickButton int
var clickAt, clickDeadline time.Time
var clickPoint point

func load(name string) image.Image {
	if v, ok := loaded[name]; ok { return v }
	f, err := assets.Open("Assets/"+name+".png")
	if err != nil { return nil }
	defer f.Close()
	i, err := png.Decode(f)
	if err != nil { return nil }
	loaded[name] = i
	return i
}
func frame(name string, index int) image.Image { return load(fmt.Sprintf("%s-%d",name,index)) }
func cursor() (p point) { u("GetCursorPos",uintptr(unsafe.Pointer(&p))); return }
func within(p point, r rect) bool { return p.x>=r.left && p.x<r.right && p.y>=r.top && p.y<r.bottom }
func distance(a,b point) float64 { return math.Hypot(float64(a.x-b.x),float64(a.y-b.y)) }
func bounds(s surface) rect { return rect{s.pos.x,s.pos.y,s.pos.x+s.width,s.pos.y+s.height} }
func workArea(s surface) rect {
	r := bounds(s)
	monitor := u("MonitorFromRect",uintptr(unsafe.Pointer(&r)),2)
	info := monitorInfo{size:uint32(unsafe.Sizeof(monitorInfo{}))}
	if u("GetMonitorInfoW",monitor,uintptr(unsafe.Pointer(&info))) != 0 { return info.work }
	u("SystemParametersInfoW",48,0,uintptr(unsafe.Pointer(&r)),0)
	return r
}

func makeSurface(w,h int32) surface {
	s := surface{width:w,height:h}
	s.hwnd = u("CreateWindowExW",0x08080088,uintptr(unsafe.Pointer(className)),uintptr(unsafe.Pointer(utf("桌面伯恩山"))),0x80000000,0,0,uintptr(w),uintptr(h),0,0,instance,0)
	s.dc = call(gdi,"CreateCompatibleDC",0)
	bi := bitmapInfo{size:40,w:w,h:-h,planes:1,bits:32}
	s.bitmap = call(gdi,"CreateDIBSection",s.dc,uintptr(unsafe.Pointer(&bi)),0,uintptr(unsafe.Pointer(&s.pixels)),0,0)
	s.previous = call(gdi,"SelectObject",s.dc,s.bitmap)
	return s
}
func (s surface) free() {
	call(gdi,"SelectObject",s.dc,s.previous)
	call(gdi,"DeleteObject",s.bitmap)
	call(gdi,"DeleteDC",s.dc)
	u("DestroyWindow",s.hwnd)
}
func (s surface) display(canvas *image.RGBA) {
	if s.pixels == 0 { return }
	dst := unsafe.Slice((*byte)(unsafe.Pointer(s.pixels)), len(canvas.Pix))
	for i:=0;i<len(dst);i+=4 { dst[i],dst[i+1],dst[i+2],dst[i+3]=canvas.Pix[i+2],canvas.Pix[i+1],canvas.Pix[i],canvas.Pix[i+3] }
	size, zero := point{s.width,s.height}, point{}
	blend := uint32(0x01ff0000)
	u("UpdateLayeredWindow",s.hwnd,0,uintptr(unsafe.Pointer(&s.pos)),uintptr(unsafe.Pointer(&size)),s.dc,uintptr(unsafe.Pointer(&zero)),0,uintptr(unsafe.Pointer(&blend)),2)
}
func paint(dst *image.RGBA, src image.Image, x,y,w,h, px,py,angle float64) {
	if src == nil { return }
	b := src.Bounds()
	c,s := math.Cos(angle), math.Sin(angle)
	for j:=0;j<dst.Rect.Dy();j++ {
		for i:=0;i<dst.Rect.Dx();i++ {
			dx,dy:=float64(i)+0.5-px,float64(j)+0.5-py
			tx,ty:=(px+c*dx+s*dy-x)/w,(py-s*dx+c*dy-y)/h
			if tx<0||tx>=1||ty<0||ty>=1 { continue }
			r,g,bb,a:=src.At(b.Min.X+int(tx*float64(b.Dx())),b.Min.Y+int(ty*float64(b.Dy()))).RGBA()
			if a==0 { continue }
			k:=dst.PixOffset(i,j)
			remain:=65535-a
			for n,value:=range [...]uint32{r,g,bb,a} { dst.Pix[k+n]=uint8((value+uint32(dst.Pix[k+n])*257*remain/65535)>>8) }
		}
	}
}
func reset(now time.Time) {
	r:=workArea(pet)
	pet.pos=point{r.right-petSize-22,r.bottom-petSize+7}
	perch=0; action=""; travel=0; remainder=0; lastActive=now;idleSince=now;clickButton=0
}
func begin(name string, now time.Time, duration time.Duration) {
	action=name;actionSince=now;actionUntil=now.Add(duration);travel=0;remainder=0
}
func step(speed, dt float64, target float64, r rect) bool {
	remainder+=speed*dt
	x:=float64(pet.pos.x)
	dx:=target-x
	if math.Abs(dx)<1 { return false }
	n:=math.Min(math.Abs(dx),math.Floor(remainder))
	if n<1 { return true }
	remainder-=n
	next:=math.Max(float64(r.left),math.Min(float64(r.right-petSize),x+math.Copysign(n,dx)))
	if next==x { return false }
	pet.pos.x=int32(next)
	travel+=math.Abs(next-x)
	direction=math.Copysign(1,dx)
	return true
}
func chooseRunTarget(r rect) float64 {
	x:=float64(pet.pos.x)
	if x<=float64(r.left)+2 { direction=1 }
	if x>=float64(r.right-petSize)-2 { direction=-1 }
	return math.Max(float64(r.left),math.Min(float64(r.right-petSize),x+direction*220))
}

func render(now time.Time, near bool) {
	canvas:=image.NewRGBA(image.Rect(0,0,petSize,petSize))
	var body, tail, expression image.Image
	var pivotX,pivotY float64
	x,y,w,h:=2.0,3.0,152.0,150.0
	hatX,hatY,hatW,hatAngle:=.445,.185,.41,0.0
	hatName:="santa-hat"
	mirror, baked:=false,false
	var eyes [][2]float64
	tailIndex:=int(tailPhase*8)%8
	elapsed:=now.Sub(actionSince).Seconds()
	switch action {
	case "walk","auto":
		body=frame("walk",int(travel/22*12)%12)
		mirror=direction>0;hatX,hatY,hatAngle=.3075,.186,math.Pi/18
	case "run":
		body=frame("run",int(travel/68*6)%6)
		mirror=direction>0;hatX,hatY,hatAngle=.31,.30,math.Pi/18
	case "wiggle":
		ms:=int(elapsed*1000)%630
		index:=ms/70*3
		if ms%70>=40 { index+=2 } else if ms%70>=20 { index++ }
		name:="wiggle";if festive { name="wiggle-santa" }
		body=frame(name,index);baked=true
	case "belly":
		body=frame("belly",int(elapsed*20)%16);tail=load("belly-tail");pivotX,pivotY=337.0/424,327.0/424
		hatX,hatY,hatW,hatAngle=.255,.56,.32,-math.Pi/12
	case "eat":
		i:=int(elapsed*15)%8
		body=frame("chew",i);tail=frame("chew-tail",0);pivotX,pivotY=326.0/424,342.0/424
		hatName="santa-hat-eating";hatX,hatY,hatW=.451,.361+float64([]int{0,1,3,5,6,5,3,1}[i])/424,.40
	case "lift":
		body=load("pendulum-lift-body");tail=load("pendulum-lift-tail");pivotX,pivotY=279.0/424,317.0/424
		hatX,hatY=.474,.15
	case "happy":
		body=load("pendulum-happy-body");tail=load("pendulum-happy-tail");pivotX,pivotY=288.0/424,348.0/424
	default:
		if perch!=0 {
			x,y,w,h=0,52,156,104
			name:="perch-wag"; if near||action=="perch-happy" {name="pendulum-perch"}
			body=frame(name,tailIndex);hatX,hatY,hatW,hatAngle=.267,.22,.40,math.Pi/18
			if action=="perch-happy" { expression=load("perch-smile") } else if now.Sub(lastActive)>=time.Minute {expression=load("perch-sad")} else {eyes=[][2]float64{{.208,.322},{.326,.347}}}
		} else {
			if near { body=load("pendulum-idle-body");tail=load("pendulum-idle-tail");pivotX,pivotY=288.0/424,348.0/424 } else {body=frame("idle",int(tailPhase*12)%12)}
			if action=="yawn" {expression=load("idle-yawn")} else if now.Sub(lastActive)>=time.Minute {expression=load("idle-sad")} else {eyes=[][2]float64{{.376,.373},{.515,.373}}}
		}
	}
	angle:=0.0
	if near||action=="belly"||action=="lift"||action=="happy"||action=="perch-happy" {angle=-(math.Sin(tailPhase*2*math.Pi)*22+6)*math.Pi/180}
	paint(canvas,tail,x,y,w,h,x+w*pivotX,y+h*pivotY,angle)
	paint(canvas,body,x,y,w,h,0,0,0)
	paint(canvas,expression,x,y,w,h,0,0,0)
	if near {
		for _,eye:=range eyes {
			ex,ey:=x+w*eye[0],y+h*eye[1]
			dx:=(float64(mouse.x-pet.pos.x)-ex)/50
			dy:=(float64(mouse.y-pet.pos.y)-ey)/50
			eyePupil(canvas,ex,ey,math.Max(-1,math.Min(1,dx)),math.Max(-1,math.Min(1,dy)))
		}
	}
	if festive&&!baked {
		hat:=load(hatName)
		if hat!=nil {
			width:=w*hatW;height:=width*float64(hat.Bounds().Dy())/float64(hat.Bounds().Dx())
			cx,cy:=x+w*hatX,y+h*hatY
			brimX,brimY:=.40,.82
			if hatName=="santa-hat-eating" {brimX=.43}
			if action=="walk"||action=="auto" {brimY=.69}
			paint(canvas,hat,cx-width*brimX,cy-height*brimY,width,height,cx,cy,hatAngle)
		}
	}
	if mirror {for y:=0;y<petSize;y++ {for x:=0;x<petSize/2;x++ {a,b:=canvas.PixOffset(x,y),canvas.PixOffset(petSize-1-x,y);for k:=0;k<4;k++ {canvas.Pix[a+k],canvas.Pix[b+k]=canvas.Pix[b+k],canvas.Pix[a+k]}}}}
	pet.display(canvas)
}
func eyePupil(c *image.RGBA,x,y,dx,dy float64) {
	for j:=int(y)-3;j<=int(y)+3;j++ {for i:=int(x)-3;i<=int(x)+3;i++ {
		px,py:=float64(i)-x,float64(j)-y
		if px*px/7+py*py/9>1 {continue}
		shade:=color.RGBA{237,221,200,255}
		if math.Hypot(px-dx*1.1,py-dy*1.1)<2.0 {shade=color.RGBA{46,25,19,255}}
		if math.Hypot(px-dx*1.1+.55,py-dy*1.1+.65)<.7 {shade=color.RGBA{255,248,239,255}}
		c.SetRGBA(i,j,shade)
	}}
}

var perchProbe point
var perchMatch uintptr
var perchRect rect

var perchCallback = syscall.NewCallback(func(h, _ uintptr) uintptr {
	if h == pet.hwnd || h == bowl.hwnd || u("IsWindowVisible", h) == 0 ||
		u("IsIconic", h) != 0 || u("GetWindow", h, 4) != 0 { return 1 }
	var r rect
	if u("GetWindowRect", h, uintptr(unsafe.Pointer(&r))) == 0 { return 1 }
	p := perchProbe
	if r.right-r.left >= petSize && r.bottom-r.top >= 90 && p.x >= r.left && p.x < r.right &&
		math.Abs(float64(p.y-r.top)) <= 36 {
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
	pet.pos.x=max32(r.left,min32(r.right-petSize,r.left+perchOffset))
	pet.pos.y=r.top-111
}
func max32(a,b int32) int32 { if a>b {return a}; return b }
func min32(a,b int32) int32 { if a<b {return a}; return b }

func detectSwipe(local point, now time.Time) {
	zone:=""
	switch {
	case perch!=0 && local.x>=12 && local.x<=67 && local.y>=54 && local.y<=89: zone="head"
	case perch==0 && action!="belly" && local.x>=25 && local.x<=115 && local.y>=20 && local.y<=61: zone="head"
	case perch==0 && local.x>=35 && local.x<=120 && local.y>=76 && local.y<=126: zone="belly"
	}
	if zone=="" {swipeZone="";return}
	if zone!=swipeZone || now.Sub(swipeTime)>850*time.Millisecond || math.Abs(float64(local.y-swipeAt.y))>16 {
		swipeZone,swipeAt,swipeTime,swipeDirection,reversals=zone,local,now,0,0
		return
	}
	dx:=local.x-swipeAt.x
	if dx>-13&&dx<13 {return}
	sign:=1
	if dx<0 {sign=-1}
	if swipeDirection!=0&&sign!=swipeDirection {reversals++}
	swipeAt,swipeDirection=local,sign
	if reversals<2 {return}
	lastActive,idleSince=now,now;swipeZone=""
	if zone=="belly" {
		if action=="belly" {actionUntil=now.Add(2800*time.Millisecond)} else {begin("belly",now,2800*time.Millisecond)}
	} else if perch!=0 {begin("perch-happy",now,1350*time.Millisecond)} else {begin("happy",now,1350*time.Millisecond)}
}

func tick(now time.Time) {
	dt:=math.Min(now.Sub(lastTick).Seconds(),.07);lastTick=now
	if hidden {return}
	mouse=cursor()
	mouseMoved:=mouse!=previousMouse
	previousMouse=mouse
	if perch!=0&&!pressed {
		var r rect
		if u("IsWindowVisible",perch)==0||u("IsIconic",perch)!=0||u("GetWindowRect",perch,uintptr(unsafe.Pointer(&r)))==0||r.right-r.left<petSize {perch=0
		} else {perchPosition(r)}
	}
	if clickButton!=0&&!pressed&&!now.Before(clickDeadline) {
		button:=clickButton;clickButton=0
		click(button,false,now)
	}
	local:=point{mouse.x-pet.pos.x,mouse.y-pet.pos.y}
	near:=distance(local,point{petSize/2,64})<120
	if pressed {
		if u("GetAsyncKeyState",uintptr(pressedButton))&0x8000==0 {
			up:=uint32(0x0202);if pressedButton==2 {up=0x0205}
			windowProc(pet.hwnd,up,0,0)
		} else if pressedButton==1 && !dragged && distance(mouse,pressAt)>=4 {
			clickButton=0;lastActive=now;perch=0;begin("lift",now,0);dragged=true
		}
	}
	if bowlDrag {
		bowl.pos=point{mouse.x-foodOffset.x,mouse.y-foodOffset.y};drawFood()
		if u("GetAsyncKeyState",1)&0x8000==0 {windowProc(bowl.hwnd,0x0202,0,0)}
	}
	if pressed&&dragged {
		pet.pos=point{pressOrigin.x+mouse.x-pressAt.x,pressOrigin.y+mouse.y-pressAt.y}
	}
	frequency:=.57
	if near||action=="belly"||action=="happy"||action=="perch-happy"||pressed {frequency=2.42}
	tailPhase=math.Mod(tailPhase+dt*frequency,1)
	if near && mouseMoved && action!="walk" && action!="run" {lastActive=now}
	if action!=""&&action!="auto"&&action!="lift"&&!now.Before(actionUntil) {
		action="";idleSince=now
	}
	if !pressed && (action==""||action=="auto"||action=="yawn"||action=="happy"||action=="perch-happy"||action=="belly") {
		if near {
			idleSince=now
			if action=="auto"||action=="yawn"&&mouseMoved {action=""}
		}
		if mouseMoved {detectSwipe(local,now)}
	}
	r:=workArea(pet)
	if !pressed && perch==0 && action=="" && !near && now.Sub(idleSince)>=15*time.Second {
		if paused||now.UnixNano()%3==0 {begin("yawn",now,1250*time.Millisecond)
		} else {
			begin("auto",now,0)
			walkTarget=float64(r.left)
			if pet.pos.x-r.left<r.right-petSize-pet.pos.x {walkTarget=float64(r.right-petSize)}
		}
	}
	if !pressed {
		switch action {
		case "auto","walk":
			speed:=48.0;if action=="walk" {speed=76}
			if !step(speed,dt,walkTarget,r) {action="";idleSince=now}
		case "run":
			if !step(245,dt,walkTarget,r) {direction=-direction;walkTarget=chooseRunTarget(r)}
		}
	}
	render(now,near)
}
func click(button int, double bool, now time.Time) {
	lastActive,idleSince=now,now
	perch=0
	r:=workArea(pet)
	direction=-1
	if button==2 {direction=1}
	if !double {
		begin("walk",now,1800*time.Millisecond)
		walkTarget=float64(r.left);if direction>0 {walkTarget=float64(r.right-petSize)}
	} else if button==1 {
		begin("wiggle",now,1260*time.Millisecond)
	} else {
		begin("run",now,5*time.Second);walkTarget=chooseRunTarget(r)
	}
}

func showFood() {
	if hidden {hidden=false;u("ShowWindow",pet.hwnd,4)}
	p:=cursor()
	bowl.pos=p
	r:=workArea(bowl)
	bowl.pos=point{max32(r.left,min32(r.right-bowl.width,p.x+14)),max32(r.top,min32(r.bottom-bowl.height,p.y+14))}
	foodVisible=true
	drawFood()
	u("ShowWindow",bowl.hwnd,4)
}
func drawFood() {
	cv:=image.NewRGBA(image.Rect(0,0,int(bowl.width),int(bowl.height)))
	paint(cv,load("food-bowl"),2,2,float64(bowl.width-4),float64(bowl.height-4),0,0,0)
	bowl.display(cv)
}
func hideFood() {foodVisible=false;bowlDrag=false;u("ShowWindow",bowl.hwnd,0)}
func trayMenu() {
	menu:=u("CreatePopupMenu")
	if menu==0 {return}
	defer u("DestroyMenu",menu)
	hatFlag,pauseFlag:=uintptr(0),uintptr(0)
	if festive {hatFlag=8};if paused {pauseFlag=8}
	visibility:="隐藏小狗";if hidden {visibility="显示小狗"}
	for _,item:=range []struct{id,flag uintptr; title string}{
		{1,0,"喂狗粮"},{2,hatFlag,"圣诞帽"},{3,pauseFlag,"暂停自动散步"},{4,0,visibility},{5,0,"回到屏幕右下角"},{6,0,"退出桌面伯恩山"},
	} {u("AppendMenuW",menu,item.flag,item.id,uintptr(unsafe.Pointer(utf(item.title))))}
	p:=cursor()
	u("SetForegroundWindow",pet.hwnd)
	switch u("TrackPopupMenu",menu,0x102,uintptr(p.x),uintptr(p.y),0,pet.hwnd,0) {
	case 1: showFood()
	case 2: festive=!festive
	case 3: paused=!paused;if paused&&action=="auto" {action="";idleSince=time.Now()}
	case 4:
		hidden=!hidden
		if hidden {u("ShowWindow",pet.hwnd,0);hideFood()} else {u("ShowWindow",pet.hwnd,4)}
	case 5: reset(time.Now());hideFood()
	case 6: u("PostQuitMessage",0)
	}
	u("PostMessageW",pet.hwnd,0,0,0)
}

func windowProc(hwnd uintptr, msg uint32, wp,lp uintptr) uintptr {
	now:=time.Now()
	switch msg {
	case 0x0010:
		u("PostQuitMessage",0);return 0
	case 0x0113:
		if hwnd==pet.hwnd {tick(now)}
		return 0
	case trayMessage:
		if lp==0x0205||lp==0x0202 {trayMenu()}
		return 0
	case 0x0201,0x0204:
		p:=cursor()
		if hwnd==bowl.hwnd&&foodVisible&&msg==0x0201 {
			foodOffset=point{p.x-bowl.pos.x,p.y-bowl.pos.y};bowlDrag=true;u("SetCapture",hwnd)
			return 0
		}
		if hwnd==pet.hwnd {
			pressed=true;pressedButton=1;if msg==0x0204 {pressedButton=2};dragged=false;pressAt=p;pressOrigin=pet.pos;u("SetCapture",hwnd)
		}
		return 0
	case 0x0200:
		p:=cursor()
		if hwnd==bowl.hwnd&&bowlDrag {
			bowl.pos=point{p.x-foodOffset.x,p.y-foodOffset.y};drawFood()
		} else if hwnd==pet.hwnd&&pressed&&wp&1!=0&&(dragged||distance(p,pressAt)>=4) {
			if !dragged {clickButton=0;lastActive=now;perch=0;begin("lift",now,0)}
			dragged=true
		}
		return 0
	case 0x0202,0x0205:
		p:=cursor()
		if hwnd==bowl.hwnd&&bowlDrag {
			bowlDrag=false;u("ReleaseCapture")
			if within(p,bounds(pet)) {
				hideFood();perch=0;clickButton=0;lastActive=now;begin("eat",now,2400*time.Millisecond)
			}
			return 0
		}
		if hwnd==pet.hwnd&&pressed && (msg==0x0202&&pressedButton==1||msg==0x0205&&pressedButton==2) {
			pressed=false;u("ReleaseCapture")
			if dragged {
				dragged=false;action="";idleSince=now
				if h,r:=findPerch(point{pet.pos.x+petSize/2,pet.pos.y+111});h!=0 {
					perch=h;perchOffset=pet.pos.x-r.left;perchPosition(r)
				} else {
					r:=workArea(pet);pet.pos.x=max32(r.left,min32(r.right-petSize,pet.pos.x));pet.pos.y=max32(r.top,min32(r.bottom-petSize,pet.pos.y))
				}
			} else if distance(p,pressAt)<5 {
				button:=1;if msg==0x0205 {button=2}
				if clickButton==button&&!now.After(clickDeadline)&&distance(p,clickPoint)<9 {
					clickButton=0;click(button,true,now)
				} else {
					if clickButton!=0 {click(clickButton,false,now)}
					clickButton=button;clickPoint=p;clickAt=now
					clickDeadline=clickAt.Add(time.Duration(u("GetDoubleClickTime"))*time.Millisecond)
				}
			}
		}
		return 0

	}
	return u("DefWindowProcW",hwnd,uintptr(msg),wp,lp)
}
func main() {
	runtime.LockOSThread()
	u("SetProcessDPIAware")
	instance=call(kernel,"GetModuleHandleW",0)
	m,_,err:=kernel.NewProc("CreateMutexW").Call(0,0,uintptr(unsafe.Pointer(utf("Local\\BerneseDesktopPet-v8"))))
	if m==0||err==syscall.Errno(183) {if m!=0 {call(kernel,"CloseHandle",m)};return}
	defer call(kernel,"CloseHandle",m)
	wc:=wndClass{size:uint32(unsafe.Sizeof(wndClass{})),proc:syscall.NewCallback(windowProc),
		instance:instance,cursor:u("LoadCursorW",0,32512),name:className}
	if u("RegisterClassExW",uintptr(unsafe.Pointer(&wc)))==0 {return}
	pet=makeSurface(petSize,petSize);defer pet.free()
	bowl=makeSurface(56,32);defer bowl.free()
	if pet.hwnd==0||bowl.hwnd==0||pet.pixels==0||bowl.pixels==0 {
		u("MessageBoxW",0,uintptr(unsafe.Pointer(utf("无法创建桌面小狗窗口。"))),uintptr(unsafe.Pointer(utf("桌面伯恩山"))),16);return
	}
	now:=time.Now();lastTick=now;reset(now);render(now,false)
	u("ShowWindow",pet.hwnd,4)
	icon=trayData{size:uint32(unsafe.Sizeof(trayData{})),hwnd:pet.hwnd,id:1,flags:7,callback:trayMessage,icon:u("LoadIconW",0,32512)}
	tip,_:=syscall.UTF16FromString("桌面伯恩山")
	copy(icon.tip[:],tip)
	if call(shell,"Shell_NotifyIconW",0,uintptr(unsafe.Pointer(&icon)))==0 {
		u("MessageBoxW",0,uintptr(unsafe.Pointer(utf("无法创建托盘菜单。"))),uintptr(unsafe.Pointer(utf("桌面伯恩山"))),16);return
	}
	defer call(shell,"Shell_NotifyIconW",2,uintptr(unsafe.Pointer(&icon)))
	u("SetTimer",pet.hwnd,1,16,0)
	defer u("KillTimer",pet.hwnd,1)
	var msg message
	for int32(u("GetMessageW",uintptr(unsafe.Pointer(&msg)),0,0,0))>0 {
		u("TranslateMessage",uintptr(unsafe.Pointer(&msg)));u("DispatchMessageW",uintptr(unsafe.Pointer(&msg)))
	}
}
