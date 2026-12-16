package main

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

var islandWindowList = sync.OnceValue(func() func(uint32, uint32) objc.ID {
	var list func(uint32, uint32) objc.ID
	purego.RegisterLibFunc(&list, purego.RTLD_DEFAULT, "CGWindowListCopyWindowInfo")
	return list
})

func islandFrontScreen() objc.ID {
	screens := islandClass("NSScreen").Send(sel("screens"))
	count := int(screens.Send(sel("count")))
	if count < 2 {
		return screens.Send(sel("firstObject"))
	}
	front := islandClass("NSWorkspace").Send(sel("sharedWorkspace")).Send(sel("frontmostApplication"))
	pid := objc.Send[int32](front, sel("processIdentifier"))
	windows := islandWindowList()(1|16, 0)
	if windows != 0 {
		defer windows.Send(sel("release"))
	}
	ownerKey, layerKey := islandString("kCGWindowOwnerPID"), islandString("kCGWindowLayer")
	for index := range int(windows.Send(sel("count"))) {
		info := windows.Send(sel("objectAtIndex:"), index)
		if objc.Send[int32](info.Send(sel("objectForKey:"), ownerKey), sel("intValue")) != pid || info.Send(sel("objectForKey:"), layerKey).Send(sel("intValue")) != 0 {
			continue
		}
		bounds := info.Send(sel("objectForKey:"), islandString("kCGWindowBounds"))
		value := func(key string) float64 {
			return objc.Send[float64](bounds.Send(sel("objectForKey:"), islandString(key)), sel("doubleValue"))
		}
		window := islandRect(value("X"), value("Y"), value("Width"), value("Height"))
		primary := objc.Send[railRect](screens.Send(sel("firstObject")), sel("frame"))
		var best objc.ID
		var largest float64
		for display := range count {
			screen := screens.Send(sel("objectAtIndex:"), display)
			area := islandOverlap(window, objc.Send[railRect](screen, sel("frame")), primary.Size.Height)
			if area > largest {
				best, largest = screen, area
			}
		}
		if best != 0 {
			return best
		}
	}
	pointer := objc.Send[railPoint](islandClass("NSEvent"), sel("mouseLocation"))
	for index := range count {
		screen := screens.Send(sel("objectAtIndex:"), index)
		if objc.Send[railRect](screen, sel("frame")).containsIslandAnchor(pointer) {
			return screen
		}
	}
	return screens.Send(sel("firstObject"))
}

func islandOverlap(window, screen railRect, primaryHeight float64) float64 {
	top := primaryHeight - screen.Origin.Y - screen.Size.Height
	width := min(window.Origin.X+window.Size.Width, screen.Origin.X+screen.Size.Width) - max(window.Origin.X, screen.Origin.X)
	height := min(window.Origin.Y+window.Size.Height, top+screen.Size.Height) - max(window.Origin.Y, top)
	return max(0, width) * max(0, height)
}
