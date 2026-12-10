package main

import (
	"image"
	"math"
	"time"
)

type ballMode uint8

const (
	noBall ballMode = iota
	soloBall
	playerBall
	ballSize      = 30
	flightSeconds = 1.4
)

type ballGame struct {
	mode                    ballMode
	started, thrown         time.Time
	screen                  rect
	leg                     int
	direction, floor, turns float64
	centerX, centerY        float64
	fromX, fromY, toX, toY  float64
}

var play ballGame
var ball surface
var ballFrame int
var ballFacesRight bool
var ballCanvas = image.NewRGBA(image.Rect(0, 0, ballSize, ballSize))

func startBall(mode ballMode, now time.Time) {
	if hidden || pressed {
		return
	}
	stopBall(now)
	hideFood()
	screen := workArea(pet)
	if screen.right-screen.left < petSize || screen.bottom-screen.top < petSize {
		return
	}
	perch, clickButton = 0, 0
	clampPet()
	action = ""
	lastActive, idleSince = now, now
	floor := max(float64(screen.top)+120, min(float64(screen.bottom)-13, float64(pet.pos.y)+petSize-20))
	pet.pos.y = int32(floor) - petSize + 20
	play = ballGame{mode: mode, started: now, screen: screen, direction: 1, floor: floor}
	if petCenter() > float64(screen.left+(screen.right-screen.left)/2) {
		play.direction = -1
	}
	setBallInput(mode == playerBall)
	drawBall(petCenter()+play.direction*69, play.floor-15)
	u("SetWindowPos", ball.hwnd, ^uintptr(0), 0, 0, 0, 0, 0x53)
}

func stopBall(now time.Time) {
	if play.mode == noBall {
		return
	}
	play = ballGame{}
	action = ""
	idleSince, lastActive = now, now
	u("ShowWindow", ball.hwnd, 0)
}

func petCenter() float64 { return float64(pet.pos.x) + petSize/2 }

func setBallInput(enabled bool) {
	// The solo ball and outbound throw let clicks reach the window behind them.
	flags := uintptr(0x08080088)
	if !enabled {
		flags |= 0x20
	}
	u("SetWindowLongW", ball.hwnd, ^uintptr(19), flags)
}

func drawBall(x, y float64) {
	play.centerX = max(float64(play.screen.left)+15, min(float64(play.screen.right)-15, x))
	play.centerY = y
	ball.pos = point{int32(math.Round(play.centerX)) - 15, int32(math.Round(y)) - 15}
	clear(ballCanvas.Pix)
	index := int(math.Floor(play.turns*32)) % 32
	paint(ballCanvas, frame("ball", (index+32)%32), 0, 0, ballSize, ballSize, 0, 0, 0)
	ball.display(ballCanvas)
}

func throwBall(now time.Time) {
	if play.mode != playerBall {
		return
	}
	if !play.thrown.IsZero() {
		if now.Sub(play.thrown).Seconds() < flightSeconds {
			return
		}
		play.leg++
	}
	play.fromX, play.fromY = play.centerX, play.centerY
	play.direction = 1
	if petCenter() >= play.centerX {
		play.direction = -1
	}
	distance := float64(120 + (play.leg%3)*35)
	play.toX = max(float64(play.screen.left)+48, min(float64(play.screen.right)-48, play.fromX-play.direction*distance))
	play.toY = play.floor - 67
	play.thrown = now
	remainder, travel = 0, 0
	setBallInput(false)
}

func updateBall(now time.Time, dt float64) {
	elapsed := now.Sub(play.started).Seconds()
	switch {
	case play.mode == soloBall && elapsed >= 60, play.mode == playerBall && elapsed >= 30:
		stopBall(now)
	case play.mode == soloBall:
		updateSoloBall(elapsed, dt)
	case play.thrown.IsZero():
		action = ""
	default:
		updateVolley(now.Sub(play.thrown).Seconds(), dt)
	}
}

func updateSoloBall(elapsed, dt float64) {
	speed, rate, count, hop := 80.0, 25.0, 16, 0.0
	action = "nudge"
	if int(elapsed/2.6)%2 == 1 {
		action = "kick"
		speed, rate, count, hop = 175, 23, 9, math.Abs(math.Sin(elapsed*8))*21
	}
	left := float64(play.screen.left) + 9
	right := max(left, float64(play.screen.right-petSize)-9)
	if (play.direction < 0 && float64(pet.pos.x) <= left) || (play.direction > 0 && float64(pet.pos.x) >= right) {
		play.direction = -play.direction
	}
	target := right
	if play.direction < 0 {
		target = left
	}
	before := pet.pos.x
	step(speed, dt, target, play.screen)
	play.turns += float64(pet.pos.x-before) / (2 * math.Pi * 13)
	ballFrame = int(elapsed*rate) % count
	ballFacesRight = play.direction > 0
	drawBall(petCenter()+play.direction*67, play.floor-13-hop)
}

func updateVolley(elapsed, dt float64) {
	returning := elapsed >= flightSeconds
	fraction := elapsed / flightSeconds
	sx, sy, ex, ey := play.fromX, play.fromY, play.toX, play.toY
	if returning {
		fraction = min(1, (elapsed-flightSeconds)/flightSeconds)
		sx, sy, ex, ey = play.toX, play.toY, play.fromX, play.floor-15
	}
	spin := -play.direction
	if returning {
		spin = play.direction
	}
	play.turns += spin * dt * 1.5
	drawBall(sx+(ex-sx)*fraction, sy+(ey-sy)*fraction-math.Sin(math.Pi*fraction)*52)

	action = ""
	if returning {
		setBallInput(true)
		if elapsed-flightSeconds < .42 {
			action = "return-ball"
			ballFrame = min(4, int((elapsed-flightSeconds)*12))
			ballFacesRight = play.direction > 0
		}
		if fraction >= 1 {
			play.thrown = time.Time{}
			play.leg++
		}
		return
	}

	target := max(float64(play.screen.left), min(float64(play.screen.right-petSize), play.toX-play.direction*44-petSize/2))
	if step(390, dt, target, play.screen) {
		action = "kick"
		ballFrame = int(elapsed*23) % 9
		ballFacesRight = direction > 0
	}
}
