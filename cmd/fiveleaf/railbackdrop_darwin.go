package main

import (
	"structs"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type railRect struct {
	_      structs.HostLayout
	Origin railPoint
	Size   railSizeValue
}

type railPoint struct {
	_ structs.HostLayout
	X float64
	Y float64
}

type railSizeValue struct {
	_      structs.HostLayout
	Width  float64
	Height float64
}

func init() { syncRailWallpaper = syncDarwinRailWallpaper }

func syncDarwinRailWallpaper(window *mygo.Window, dock *railDock, active bool) {
	if active && dock.wallpaper != nil || !active && dock.wallpaper == nil {
		return
	}
	if !active {
		cleanup := dock.wallpaper
		dock.wallpaper = nil
		window.Update(cleanup)
		return
	}
	window.Update(func() { addDarwinRailWallpaper(window, dock) })
}

func addDarwinRailWallpaper(window *mygo.Window, dock *railDock) {
	if dock.wallpaper != nil {
		return
	}
	native := objc.ID(window.NativeHandle())
	content := native.Send(sel("contentView"))
	if content == 0 {
		return
	}
	screen := native.Send(sel("screen"))
	if screen == 0 {
		return
	}
	workspace := objc.ID(objc.GetClass("NSWorkspace")).Send(sel("sharedWorkspace"))
	url := workspace.Send(sel("desktopImageURLForScreen:"), screen)
	if url == 0 || !objc.Send[bool](url, sel("isFileURL")) {
		return
	}
	image := objc.ID(objc.GetClass("NSImage")).Send(sel("alloc")).Send(sel("initWithContentsOfURL:"), url)
	defer image.Send(sel("release"))
	if image == 0 || !objc.Send[bool](image, sel("isValid")) {
		return
	}
	view := objc.ID(objc.GetClass("NSImageView")).Send(sel("alloc")).Send(sel("init"))
	if view == 0 {
		return
	}
	defer view.Send(sel("release"))
	view.Send(sel("setImage:"), image)
	view.Send(sel("setImageScaling:"), uintptr(3))
	view.Send(sel("setFrame:"), railWallpaperFrame(image, objc.Send[railRect](content, sel("bounds"))))
	content.Send(sel("addSubview:positioned:relativeTo:"), view, ^uintptr(0), 0)
	dock.wallpaper = func() { view.Send(sel("removeFromSuperview")) }
}

func railWallpaperFrame(image objc.ID, bounds railRect) railRect {
	imageSize := objc.Send[railSizeValue](image, sel("size"))
	if imageSize.Width <= 0 || imageSize.Height <= 0 {
		return bounds
	}
	scale := max(bounds.Size.Width/imageSize.Width, bounds.Size.Height/imageSize.Height)
	width, height := imageSize.Width*scale, imageSize.Height*scale
	return railRect{
		Origin: railPoint{X: (bounds.Size.Width - width) / 2, Y: (bounds.Size.Height - height) / 2},
		Size:   railSizeValue{Width: width, Height: height},
	}
}

func sel(name string) objc.SEL { return objc.RegisterName(name) }
