package tray

import (
	"encoding/binary"
	"image"
	"syscall"
	"unsafe"
)

var (
	gdi32 = syscall.NewLazyDLL("gdi32.dll")

	procGetIconInfo              = user32.NewProc("GetIconInfo")
	procCreateIconFromResourceEx = user32.NewProc("CreateIconFromResourceEx")
	procGetDC                    = user32.NewProc("GetDC")
	procReleaseDC                = user32.NewProc("ReleaseDC")
	procGetDIBits                = gdi32.NewProc("GetDIBits")
	procGetObjectW               = gdi32.NewProc("GetObjectW")
	procDeleteObject             = gdi32.NewProc("DeleteObject")
)

type iconInfo struct {
	icon, xHot, yHot uint32
	mask, color      uintptr
}

type bitmap struct {
	kind, width, height, widthBytes int32
	planes, bits                    uint16
	data                            uintptr
}

const bmiHeader = 40 // BITMAPINFOHEADER's size

// mutedIcon is a copy of icon with the mute mark in front (0: it couldn't be made, and the icon stays as it is).
func mutedIcon(icon uintptr) uintptr {
	img := iconPicture(icon)
	if img == nil {
		return 0
	}
	drawMuted(img)
	return iconOf(img)
}

func dibHeader(w, h int) []byte {
	b := make([]byte, bmiHeader+12) // GetDIBits may write three colour masks behind it
	le := binary.LittleEndian
	le.PutUint32(b[0:], bmiHeader)
	le.PutUint32(b[4:], uint32(int32(w)))
	le.PutUint32(b[8:], uint32(int32(h)))
	le.PutUint16(b[12:], 1)
	le.PutUint16(b[14:], 32)
	return b
}

// iconPicture reads an icon's pixels (nil: it has no coloured picture).
func iconPicture(icon uintptr) *image.NRGBA {
	var ii iconInfo
	if r, _, _ := procGetIconInfo.Call(icon, uintptr(unsafe.Pointer(&ii))); r == 0 {
		return nil
	}
	for _, h := range []uintptr{ii.mask, ii.color} {
		if h != 0 {
			defer procDeleteObject.Call(h)
		}
	}
	var bm bitmap
	if ii.color == 0 {
		return nil
	}
	if r, _, _ := procGetObjectW.Call(ii.color, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); r == 0 {
		return nil
	}
	w, h := int(bm.width), int(bm.height)
	if w <= 0 || h <= 0 || w > 256 || h > 256 {
		return nil
	}
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		return nil
	}
	defer procReleaseDC.Call(0, dc)
	head, pix := dibHeader(w, -h), make([]byte, 4*w*h) // from the top down
	if r, _, _ := procGetDIBits.Call(dc, ii.color, 0, uintptr(h), uintptr(unsafe.Pointer(&pix[0])), uintptr(unsafe.Pointer(&head[0])), 0); int(r) != h {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	seen := false
	for i := 0; i < len(pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pix[i+2], pix[i+1], pix[i], pix[i+3]
		seen = seen || pix[i+3] != 0
	}
	if !seen { // an icon without an alpha channel
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	return img
}

// iconOf makes an icon of a picture (0: Windows didn't). Its bytes are an icon resource's: the header with twice the
// height, the colours from the bottom up, and an empty mask, since the colours have their alpha.
func iconOf(img *image.NRGBA) uintptr {
	w, h := img.Bounds().Dx(), img.Bounds().Dy()
	b := dibHeader(w, 2*h)[:bmiHeader]
	for y := h - 1; y >= 0; y-- {
		for x := 0; x < w; x++ {
			c := img.NRGBAAt(x, y)
			b = append(b, c.B, c.G, c.R, c.A)
		}
	}
	b = append(b, make([]byte, (w+31)/32*4*h)...)
	r, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)), 1, 0x00030000, uintptr(w), uintptr(h), 0)
	return r
}
