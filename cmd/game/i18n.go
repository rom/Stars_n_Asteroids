//go:build js && wasm

package main

import (
	"fmt"
	"strings"
	"syscall/js"
)

// The page owns the language: it picks one, shows the flags and has the
// Swedish texts (web/static/js/lang/sv.js). The client keeps a copy of the texts, as
// a call into JavaScript for every line drawn would be slow. The English text
// is the key, so a missing translation shows English.
var (
	swedish = map[string]string{}
	inSwed  bool
)

// mark returns s unchanged. It marks text that is translated when shown.
func mark(s string) string { return s }

// tr returns the text in the current language. Parameters come in pairs,
// name and value: tr("LEVEL {n}", "n", 3).
func tr(s string, params ...any) string {
	if sv, ok := swedish[s]; ok && inSwed {
		s = sv
	}
	for i := 0; i+1 < len(params); i += 2 {
		s = strings.ReplaceAll(s, "{"+params[i].(string)+"}", fmt.Sprint(params[i+1]))
	}
	return s
}

// setupLang takes over the page's language and calls changed after a flag
// has been pressed.
func setupLang(changed func()) {
	page := win.Get("i18n")
	table := page.Get("sv")
	keys := win.Get("Object").Call("keys", table)
	for i := 0; i < keys.Length(); i++ {
		k := keys.Index(i).String()
		swedish[k] = table.Get(k).String()
	}
	inSwed = page.Call("lang").String() == "sv"
	page.Call("onLang", js.FuncOf(func(_ js.Value, args []js.Value) any {
		inSwed = args[0].String() == "sv"
		changed()
		return nil
	}))
}

var flagsShown = true

// showFlags shows the page's language flags, or hides them in flight.
func showFlags(on bool) {
	if on != flagsShown {
		flagsShown = on
		win.Get("i18n").Call("showFlags", on)
	}
}
