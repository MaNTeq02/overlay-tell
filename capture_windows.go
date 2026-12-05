package main

// Windows Graphics Capture supplies frames for a selected HWND even while
// another app covers it. The capture objects live on the UI's locked OS thread.
import (
	"bytes"
	"fmt"
	"image"
	"strings"
	"syscall"
	"unsafe"
)

type com struct{ table *[128]uintptr }
type guid struct {
	a    uint32
	b, c uint16
	d    [8]byte
}

// All capture calls run on one OS thread.
var interfaceIDs = map[string]*guid{}

func iid(s string) *guid {
	if id := interfaceIDs[s]; id != nil {
		return id
	}
	var g guid
	hr, _, _ := syscall.NewLazyDLL("ole32.dll").NewProc("CLSIDFromString").Call(uintptr(unsafe.Pointer(utf16("{"+s+"}"))), uintptr(unsafe.Pointer(&g)))
	if int32(hr) < 0 {
		panic("invalid interface ID: " + s)
	}
	interfaceIDs[s] = &g
	return &g
}

//go:uintptrescapes
func (obj *com) call(slot int, args ...uintptr) uintptr {
	vt := obj.table
	hr, _, _ := syscall.SyscallN(vt[slot], append([]uintptr{uintptr(unsafe.Pointer(obj))}, args...)...)
	return hr
}
func (obj *com) release() {
	if obj != nil {
		obj.call(2)
	}
}
func (obj *com) query(id string) (*com, error) {
	var out *com
	hr := obj.call(0, uintptr(unsafe.Pointer(iid(id))), uintptr(unsafe.Pointer(&out)))
	return out, checked("QueryInterface", hr)
}
func checked(op string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("%s (0x%08X)", op, uint32(hr))
	}
	return nil
}

var combase = syscall.NewLazyDLL("combase.dll")

func factory(class, id string) (*com, error) {
	var h uintptr
	hr, _, _ := combase.NewProc("WindowsCreateString").Call(uintptr(unsafe.Pointer(utf16(class))), uintptr(len(class)), uintptr(unsafe.Pointer(&h)))
	if err := checked(class, hr); err != nil {
		return nil, err
	}
	defer combase.NewProc("WindowsDeleteString").Call(h)
	var out *com
	hr, _, _ = combase.NewProc("RoGetActivationFactory").Call(h, uintptr(unsafe.Pointer(iid(id))), uintptr(unsafe.Pointer(&out)))
	return out, checked(strings.TrimPrefix(class, "Windows.Graphics.Capture."), hr)
}
func closeObject(obj *com) {
	if obj == nil {
		return
	}
	closer, err := obj.query("30D5A829-7FA4-4026-83BB-D75BAE4EA99E")
	if err == nil {
		closer.call(6)
		closer.release()
	}
	obj.release()
}

type capture struct {
	arrivalToken                                                 int64
	subscribed                                                   bool
	device, context, surfaceDevice, item, pool, session, staging *com
	size                                                         image.Point
	pixels                                                       []byte
}

func (c *capture) close() {
	if c.subscribed {
		frameWindow.Store(0)
		c.pool.call(9, uintptr(c.arrivalToken))
		frameQueued.Store(false)
	}
	closeObject(c.session)
	closeObject(c.pool)
	c.staging.release()
	c.item.release()
	c.surfaceDevice.release()
	c.context.release()
	c.device.release()
	*c = capture{}
}

type size32 struct{ w, h int32 }

func (s size32) packed() uintptr { return uintptr(uint32(s.w)) | uintptr(uint32(s.h))<<32 }

func startCapture(hwnd uintptr) (*capture, error) {
	c := &capture{}
	if err := c.init(hwnd); err != nil {
		c.close()
		return nil, err
	}
	return c, nil
}
func (c *capture) init(hwnd uintptr) error {
	d3d := syscall.NewLazyDLL("d3d11.dll")
	var hr uintptr
	for _, driver := range []uintptr{1, 5} { // Hardware, then WARP.
		hr, _, _ = d3d.NewProc("D3D11CreateDevice").Call(0, driver, 0, 0x20, 0, 0, 7, uintptr(unsafe.Pointer(&c.device)), 0, uintptr(unsafe.Pointer(&c.context)))
		if int32(hr) >= 0 {
			break
		}
	}
	if err := checked("D3D11CreateDevice", hr); err != nil {
		return err
	}
	dxgi, err := c.device.query("54EC77FA-1377-44E6-8C32-88FD5F44C84C")
	if err != nil {
		return err
	}
	defer dxgi.release()
	hr, _, _ = d3d.NewProc("CreateDirect3D11DeviceFromDXGIDevice").Call(uintptr(unsafe.Pointer(dxgi)), uintptr(unsafe.Pointer(&c.surfaceDevice)))
	if err = checked("CreateDirect3D11DeviceFromDXGIDevice", hr); err != nil {
		return err
	}
	// The D3D helper returns IInspectable. Pass the exact WinRT interface
	// required by CreateFreeThreaded.
	inspectable := c.surfaceDevice
	c.surfaceDevice, err = inspectable.query("A37624AB-8D5F-4650-9D3E-9EAE3D9BC670")
	inspectable.release()
	if err != nil {
		return err
	}
	items, err := factory("Windows.Graphics.Capture.GraphicsCaptureItem", "3628E81B-3CAC-4C60-B7F4-23CE0E0C3356")
	if err != nil {
		return err
	}
	defer items.release()
	hr = items.call(3, hwnd, uintptr(unsafe.Pointer(iid("79C3F95B-31F7-4EC2-A464-632EF5D30760"))), uintptr(unsafe.Pointer(&c.item)))
	if err = checked("CreateForWindow", hr); err != nil {
		return err
	}
	var size size32
	if err = checked("Capture item size", c.item.call(7, uintptr(unsafe.Pointer(&size)))); err != nil {
		return err
	}
	if size.w < 1 || size.h < 1 || int64(size.w)*int64(size.h) > 32000000 {
		return fmt.Errorf("unsupported call window size")
	}
	c.size = image.Pt(int(size.w), int(size.h))
	pools, err := factory("Windows.Graphics.Capture.Direct3D11CaptureFramePool", "589B103F-6BBC-5DF5-A991-02E28B3B66D5")
	if err != nil {
		return err
	}
	defer pools.release()
	hr = pools.call(6, uintptr(unsafe.Pointer(c.surfaceDevice)), 87, 2, size.packed(), uintptr(unsafe.Pointer(&c.pool)))
	if err = checked("CreateFreeThreaded", hr); err != nil {
		return err
	}
	hr = c.pool.call(10, uintptr(unsafe.Pointer(c.item)), uintptr(unsafe.Pointer(&c.session)))
	if err = checked("CreateCaptureSession", hr); err != nil {
		return err
	}
	// The pointer may be resting on the very icon being measured.
	if options, err := c.session.query("2C39AE40-7D2E-5044-804E-8B6799D4CF9E"); err == nil {
		options.call(7, 0)
		options.release()
	}
	// Newer Windows capture runtimes expose a minimum frame interval.
	// A zero TimeSpan requests no artificial delay between source updates.
	if options, err := c.session.query("67C0EA62-1F85-5061-925A-239BE0AC09CB"); err == nil {
		options.call(7, 0) // IGraphicsCaptureSession5::put_MinUpdateInterval
		options.release()
	}
	c.subscribe()
	return checked("StartCapture", c.session.call(6))
}

type textureDescription struct {
	width, height, mips, layers, format, samples, quality, usage, bind, cpuAccess, misc uint32
}
type mappedResource struct {
	data                 unsafe.Pointer
	rowPitch, depthPitch uint32
}

func (c *capture) next() ([]byte, error) {
	var frame *com
	hr := c.pool.call(7, uintptr(unsafe.Pointer(&frame)))
	if err := checked("TryGetNextFrame", hr); err != nil {
		return nil, err
	}
	if frame == nil {
		return nil, nil
	}
	// The pool has two buffers. Prefer the newer frame after UI work or
	// scheduler stalls, without waiting for another frame to arrive.
	var newer *com
	hr = c.pool.call(7, uintptr(unsafe.Pointer(&newer)))
	if err := checked("TryGetNextFrame", hr); err != nil {
		closeObject(frame)
		return nil, err
	}
	if newer != nil {
		closeObject(frame)
		frame = newer
	}
	defer closeObject(frame)
	var size size32
	if err := checked("Frame size", frame.call(8, uintptr(unsafe.Pointer(&size)))); err != nil {
		return nil, err
	}
	if c.size != image.Pt(int(size.w), int(size.h)) {
		return nil, fmt.Errorf("اندازهٔ پنجره تغییر کرد. دوباره انتخابش کن.")
	}
	var surface *com
	if err := checked("Frame surface", frame.call(6, uintptr(unsafe.Pointer(&surface)))); err != nil {
		return nil, err
	}
	defer surface.release()
	access, err := surface.query("A9B3D012-3DF2-4EE3-B8D1-8695F457D3C1")
	if err != nil {
		return nil, err
	}
	defer access.release()
	var texture *com
	hr = access.call(3, uintptr(unsafe.Pointer(iid("6F15AAF2-D208-4E89-9AB4-489535D34F9C"))), uintptr(unsafe.Pointer(&texture)))
	if err = checked("GetInterface(texture)", hr); err != nil {
		return nil, err
	}
	defer texture.release()
	first := c.staging == nil
	if first {
		var desc textureDescription
		texture.call(10, uintptr(unsafe.Pointer(&desc)))
		if desc.width != uint32(size.w) || desc.height != uint32(size.h) || desc.format != 87 {
			return nil, fmt.Errorf("unsupported frame format")
		}
		desc.usage = 3
		desc.bind = 0
		desc.cpuAccess = 0x20000
		desc.misc = 0
		hr = c.device.call(5, uintptr(unsafe.Pointer(&desc)), 0, uintptr(unsafe.Pointer(&c.staging)))
		if err = checked("CreateTexture2D", hr); err != nil {
			return nil, err
		}
		c.pixels = make([]byte, c.size.X*c.size.Y*4)
	}
	c.context.call(47, uintptr(unsafe.Pointer(c.staging)), uintptr(unsafe.Pointer(texture)))
	var mapped mappedResource
	hr = c.context.call(14, uintptr(unsafe.Pointer(c.staging)), 0, 1, 0, uintptr(unsafe.Pointer(&mapped)))
	if err = checked("Map", hr); err != nil {
		return nil, err
	}
	defer c.context.call(15, uintptr(unsafe.Pointer(c.staging)), 0)
	width := c.size.X * 4
	changed := first
	for y := 0; y < c.size.Y; y++ {
		row := unsafe.Slice((*byte)(unsafe.Add(mapped.data, y*int(mapped.rowPitch))), width)
		dest := c.pixels[y*width : (y+1)*width]
		if !first && bytes.Equal(dest, row) {
			continue
		}
		copy(dest, row)
		changed = true
	}
	if !changed {
		return nil, nil
	}
	return c.pixels, nil
}
