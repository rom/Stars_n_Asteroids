//go:build js && wasm

// Command game is the Stars n Asteroids browser client. It compiles to
// WebAssembly and draws on an HTML canvas.
package main

import (
	"math"
	"strconv"
	"syscall/js"
)

var (
	win    = js.Global()
	doc    = win.Get("document")
	canvas js.Value
	ctx    js.Value
	scale  = 1.0
	stage  js.Value // element the canvas is fitted into (inside the safe area)

	touchUI    bool     // on-screen controls enabled
	touchShown bool     // ... and currently visible
	touchEl    js.Value // their container
	tapX, tapY float64  // last canvas tap, in playfield coordinates

	keys    = map[string]bool{} // currently held
	pressed = map[string]bool{} // went down since the last frame

	g   *game
	snd = &audio{}
)

// down reports whether any key bound to the action is held.
func down(a action) bool {
	for _, c := range cfg.keys[a] {
		if c != "" && keys[c] {
			return true
		}
	}
	return keys["Touch:"+actNames[a]]
}

// hit reports whether a key bound to the action went down this frame.
func hit(a action) bool {
	for _, c := range cfg.keys[a] {
		if c != "" && pressed[c] {
			return true
		}
	}
	return pressed["Touch:"+actNames[a]]
}

// rawHit checks fixed (non-remappable) keys, used by the menus.
func rawHit(codes ...string) bool {
	for _, c := range codes {
		if pressed[c] {
			return true
		}
	}
	return false
}

func press(code string) {
	if !keys[code] {
		pressed[code] = true
	}
	keys[code] = true
}

// try runs f, swallowing JavaScript exceptions (e.g. blocked localStorage).
func try(f func()) {
	defer func() { recover() }()
	f()
}

func listen(target js.Value, event string, f func(e js.Value)) {
	target.Call("addEventListener", event, js.FuncOf(func(_ js.Value, args []js.Value) any {
		f(args[0])
		return nil
	}), map[string]any{"passive": false})
}

// resize fits the canvas to the screen and picks the playfield size.
//
// The playfield takes the shape of the available space, so phones and tablets
// are filled edge to edge in either orientation instead of showing a small
// letterboxed picture. The short side is 720 logical units, or 540 on small
// screens so that everything is drawn larger there. Extreme shapes (beyond
// 21:9) are letterboxed.
func resize() {
	r := stage.Call("getBoundingClientRect")
	sw, sh := r.Get("width").Float(), r.Get("height").Float()
	if sw < 50 || sh < 50 {
		return
	}
	short := 720.0
	if math.Min(sw, sh) < 600 {
		short = 540
	}
	const maxAspect = 21.0 / 9
	oldW, oldH := W, H
	if sw >= sh {
		H = short
		W = math.Round(short * math.Min(sw/sh, maxAspect))
	} else {
		W = short
		H = math.Round(short * math.Min(sh/sw, maxAspect))
	}

	cw := math.Min(sw, sh*W/H)
	ch := cw * H / W
	dpr := win.Get("devicePixelRatio").Float()
	if dpr < 1 || math.IsNaN(dpr) {
		dpr = 1
	}
	if dpr > 2 {
		dpr = 2
	}
	canvas.Set("width", math.Round(cw*dpr))
	canvas.Set("height", math.Round(ch*dpr))
	style := canvas.Get("style")
	style.Set("width", ftoa(math.Round(cw))+"px")
	style.Set("height", ftoa(math.Round(ch))+"px")
	scale = cw * dpr / W
	if g != nil {
		g.resized(oldW, oldH)
	}
}

// setTouchUI switches the on-screen controls on. It is called at start-up on
// touch-first devices, and on the first touch anywhere else.
func setTouchUI() {
	if !touchUI {
		touchUI = true
		doc.Get("body").Get("classList").Call("add", "touch")
	}
}

func noteTouch(e js.Value) {
	if t := e.Get("pointerType"); t.Type() == js.TypeString && t.String() == "touch" {
		setTouchUI()
	}
}

func isTyping(e js.Value) bool {
	t := e.Get("target")
	return t.Truthy() && t.Get("tagName").Truthy() && t.Get("tagName").String() == "INPUT"
}

func setupInput() {
	listen(win, "keydown", func(e js.Value) {
		snd.unlock()
		code := e.Get("code").String()
		if settingsOpen {
			settingsKeyDown(code, e)
			return
		}
		if isTyping(e) {
			return
		}
		if !e.Get("repeat").Bool() {
			press(code)
		}
		switch code {
		case "ArrowUp", "ArrowDown", "ArrowLeft", "ArrowRight", "Space":
			e.Call("preventDefault")
		default:
			if isBound(code) && !e.Get("ctrlKey").Bool() && !e.Get("metaKey").Bool() {
				e.Call("preventDefault")
			}
		}
	})
	listen(win, "keyup", func(e js.Value) {
		delete(keys, e.Get("code").String())
	})
	listen(win, "blur", func(js.Value) {
		clear(keys)
		g.autoPause()
	})
	listen(doc, "visibilitychange", func(js.Value) {
		if doc.Get("hidden").Bool() {
			clear(keys)
			g.autoPause()
		}
	})
	listen(win, "resize", func(js.Value) { resize() })
	listen(win, "orientationchange", func(js.Value) { resize() })
	if vv := win.Get("visualViewport"); vv.Truthy() {
		listen(vv, "resize", func(js.Value) { resize() })
	}
	listen(canvas, "pointerdown", func(e js.Value) {
		snd.unlock()
		noteTouch(e)
		// Remember where the tap landed, in playfield coordinates.
		r := canvas.Call("getBoundingClientRect")
		if w := r.Get("width").Float(); w > 0 {
			tapX = (e.Get("clientX").Float() - r.Get("left").Float()) * W / w
			tapY = (e.Get("clientY").Float() - r.Get("top").Float()) * H / r.Get("height").Float()
		}
		pressed["Tap"] = true
		e.Call("preventDefault")
	})
	listen(doc, "contextmenu", func(e js.Value) { e.Call("preventDefault") })

	// On-screen buttons for touch devices.
	btns := doc.Call("querySelectorAll", ".tb")
	for i := 0; i < btns.Length(); i++ {
		b := btns.Index(i)
		code := "Touch:" + b.Get("dataset").Get("act").String()
		on := func() {
			press(code)
			b.Get("classList").Call("add", "on")
		}
		off := func(js.Value) {
			delete(keys, code)
			b.Get("classList").Call("remove", "on")
		}
		listen(b, "pointerdown", func(e js.Value) {
			snd.unlock()
			noteTouch(e)
			e.Call("preventDefault")
			// Touches are captured by the element they start on; let go of
			// that so a thumb can slide from one button to the next.
			try(func() { b.Call("releasePointerCapture", e.Get("pointerId")) })
			on()
		})
		listen(b, "pointerenter", func(e js.Value) {
			if e.Get("buttons").Int() > 0 {
				on()
			}
		})
		listen(b, "pointerup", off)
		listen(b, "pointercancel", off)
		listen(b, "pointerleave", off)
	}
}

// showTouch shows the on-screen controls only while actually flying.
func showTouch(on bool) {
	if on != touchShown {
		touchShown = on
		touchEl.Get("classList").Call("toggle", "hidden", !on)
		if !on {
			for a := range actNames {
				delete(keys, "Touch:"+actNames[a])
			}
		}
	}
}

func main() {
	canvas = doc.Call("getElementById", "game")
	ctx = canvas.Call("getContext", "2d")
	stage = doc.Call("getElementById", "stage")
	touchEl = doc.Call("getElementById", "touch")
	if m := win.Call("matchMedia", "(pointer: coarse)"); m.Get("matches").Bool() {
		setTouchUI()
	}
	resize()

	g = newGame()
	// ?level=N starts a practice run on level N.
	try(func() {
		q := win.Get("URLSearchParams").New(win.Get("location").Get("search")).Call("get", "level")
		if q.Type() == js.TypeString {
			g.practice, _ = strconv.Atoi(q.String())
		}
	})
	fetchScores()
	setupSettings()
	setupInput()
	setupEntryForm()
	setupLang(relabel)
	relabel()

	last := -1.0
	var frame js.Func
	frame = js.FuncOf(func(_ js.Value, args []js.Value) any {
		now := args[0].Float() / 1000
		dt := 0.0
		if last >= 0 {
			dt = math.Min(now-last, 0.05)
		}
		last = now
		if !settingsOpen {
			g.update(dt)
		}
		showGear(!settingsOpen && (g.st == stTitle || g.st == stPlay && g.paused))
		showFlags(g.st != stPlay || g.paused)
		showTouch(!settingsOpen && g.st == stPlay && !g.paused)
		g.draw()
		snd.tick()
		clear(pressed)
		win.Call("requestAnimationFrame", frame)
		return nil
	})
	win.Call("requestAnimationFrame", frame)
	select {}
}
