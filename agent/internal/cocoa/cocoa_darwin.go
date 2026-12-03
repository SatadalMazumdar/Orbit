// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package cocoa

import (
	"fmt"
	"log"
	"runtime"
	"runtime/debug"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// ID is an Objective-C object (nil = 0).
type ID = objc.ID

// Rect is NSRect / CGRect (origin bottom-left on macOS); Size is NSSize; Point is NSPoint.
type Rect struct{ X, Y, W, H float64 }
type Size struct{ W, H float64 }
type Point struct{ X, Y float64 }

func init() {
	// Every init runs on the process's first thread: locking here keeps main() — and so [Run] — on the main thread,
	// which AppKit requires.
	runtime.LockOSThread()
}

var (
	loadMu  sync.Mutex
	loaded  = map[string]uintptr{}
	libSys  uintptr
	selMu   sync.RWMutex
	selByID = map[string]objc.SEL{}

	pthreadMainNP  func() int32
	dispatchAsyncF func(queue, ctx, fn uintptr)
	poolPush       func() uintptr
	poolPop        func(uintptr)
	mainQueue      uintptr
	mainTrampoline uintptr
	dispatchAfterF func(when uint64, queue, ctx, fn uintptr)
	dispatchTimeFn func(when uint64, delta int64) uint64

	// the exact timers (AfterExact): a one-shot dispatch timer source with no leeway
	sourceTimerType uintptr // DISPATCH_SOURCE_TYPE_TIMER (&_dispatch_source_type_timer)
	sourceCreate    func(typ, handle, mask, queue uintptr) uintptr
	sourceSetTimer  func(src uintptr, start, interval, leeway uint64)
	sourceSetFn     func(src, fn uintptr)
	sourceCancel    func(src uintptr)
	objSetContext   func(obj, ctx uintptr)
	objResume       func(obj uintptr)
	objRelease      func(obj uintptr)
	exactTrampoline uintptr
)

func init() {
	var err error
	libSys, err = purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(fmt.Errorf("cocoa: %w", err))
	}
	purego.RegisterLibFunc(&pthreadMainNP, libSys, "pthread_main_np")
	purego.RegisterLibFunc(&dispatchAsyncF, libSys, "dispatch_async_f")
	purego.RegisterLibFunc(&dispatchAfterF, libSys, "dispatch_after_f")
	purego.RegisterLibFunc(&dispatchTimeFn, libSys, "dispatch_time")
	mainQueue, err = purego.Dlsym(libSys, "_dispatch_main_q") // dispatch_get_main_queue() is &_dispatch_main_q
	if err != nil {
		panic(fmt.Errorf("cocoa: %w", err))
	}
	if sourceTimerType, err = purego.Dlsym(libSys, "_dispatch_source_type_timer"); err != nil {
		panic(fmt.Errorf("cocoa: %w", err))
	}
	purego.RegisterLibFunc(&sourceCreate, libSys, "dispatch_source_create")
	purego.RegisterLibFunc(&sourceSetTimer, libSys, "dispatch_source_set_timer")
	purego.RegisterLibFunc(&sourceSetFn, libSys, "dispatch_source_set_event_handler_f")
	purego.RegisterLibFunc(&sourceCancel, libSys, "dispatch_source_cancel")
	purego.RegisterLibFunc(&objSetContext, libSys, "dispatch_set_context")
	purego.RegisterLibFunc(&objResume, libSys, "dispatch_resume")
	purego.RegisterLibFunc(&objRelease, libSys, "dispatch_release")
	objcLib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic(fmt.Errorf("cocoa: %w", err))
	}
	purego.RegisterLibFunc(&poolPush, objcLib, "objc_autoreleasePoolPush")
	purego.RegisterLibFunc(&poolPop, objcLib, "objc_autoreleasePoolPop")
	mainTrampoline = purego.NewCallback(runQueued)
	exactTrampoline = purego.NewCallback(runExact)
	Load("Foundation")
}

// Load opens /System/Library/Frameworks/<name>.framework once (its classes register with the runtime) and returns
// its handle; 0 when it can't be opened (logged).
func Load(name string) uintptr {
	loadMu.Lock()
	defer loadMu.Unlock()
	if h, ok := loaded[name]; ok {
		return h
	}
	path := "/System/Library/Frameworks/" + name + ".framework/" + name
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		log.Printf("cocoa: can't load %s: %v", name, err)
	}
	loaded[name] = h
	return h
}

// Func binds the C function name of framework (Load name; "" = libSystem) to fptr (a pointer to a func variable).
// False when the symbol is missing (older macOS).
func Func(fptr any, framework, name string) bool {
	h := libSys
	if framework != "" {
		h = Load(framework)
	}
	if h == 0 {
		return false
	}
	sym, err := purego.Dlsym(h, name)
	if err != nil {
		return false
	}
	purego.RegisterFunc(fptr, sym)
	return true
}

// Sym is the address of a C global (e.g. a string constant: read it with *(*ID)(unsafe.Pointer(Sym(…)))).
func Sym(framework, name string) uintptr {
	h := Load(framework)
	if h == 0 {
		return 0
	}
	p, _ := purego.Dlsym(h, name)
	return p
}

// StringConst reads an NSString * global such as NSPasteboardTypeString; nil when missing.
func StringConst(framework, name string) ID {
	p := Sym(framework, name)
	if p == 0 {
		return 0
	}
	return *(*ID)(Ptr(p))
}

// Sel is a cached selector.
func Sel(name string) objc.SEL {
	selMu.RLock()
	s, ok := selByID[name]
	selMu.RUnlock()
	if ok {
		return s
	}
	s = objc.RegisterName(name)
	selMu.Lock()
	selByID[name] = s
	selMu.Unlock()
	return s
}

// Class is the class object (an ID receiving class messages); nil when the class doesn't exist on this macOS.
func Class(name string) ID { return ID(objc.GetClass(name)) }

// Send sends sel with args and returns an object (or nothing useful for void methods).
func Send(id ID, sel string, args ...any) ID {
	if id == 0 {
		return 0
	}
	return id.Send(Sel(sel), args...)
}

// Get sends sel and returns a value of type T (bool, int, float64, uint64, a struct such as Rect, …).
func Get[T any](id ID, sel string, args ...any) T {
	var zero T
	if id == 0 {
		return zero
	}
	return objc.Send[T](id, Sel(sel), args...)
}

// SendSuper calls the superclass implementation of sel on self (inside a method defined with [Define]).
func SendSuper(self ID, sel string, args ...any) ID { return self.SendSuper(Sel(sel), args...) }

// New is [[class alloc] init] (retained: release it or keep it forever).
func New(class string) ID { return Send(Send(Class(class), "alloc"), "init") }

// Retain keeps id alive past the current autorelease pool.
func Retain(id ID) ID { return Send(id, "retain") }

// Release balances New / Retain.
func Release(id ID) { Send(id, "release") }

// String is an autoreleased NSString with s (invalid UTF-8 is replaced).
func String(s string) ID {
	b := []byte(s)
	if len(b) == 0 {
		return Send(Class("NSString"), "string")
	}
	ns := Send(Send(Class("NSString"), "alloc"), "initWithBytes:length:encoding:", unsafe.Pointer(&b[0]), uint64(len(b)), uint64(4)) // NSUTF8StringEncoding
	runtime.KeepAlive(b)
	if ns == 0 {
		return Send(Class("NSString"), "string")
	}
	return Send(ns, "autorelease")
}

// GoString copies an NSString (nil → "").
func GoString(ns ID) string {
	if ns == 0 {
		return ""
	}
	p := Get[uintptr](ns, "UTF8String")
	if p == 0 {
		return ""
	}
	return CString(p)
}

// Ptr turns a C address (returned as uintptr by a C call) into a pointer, without vet's uintptr warning: the memory
// is C's, never Go's, so the GC doesn't move it.
func Ptr(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

// CString copies a NUL-terminated C string at p.
func CString(p uintptr) string {
	if p == 0 {
		return ""
	}
	n := 0
	for *(*byte)(Ptr(p + uintptr(n))) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(Ptr(p)), n))
}

// Data is an autoreleased NSData copy of b.
func Data(b []byte) ID {
	if len(b) == 0 {
		return Send(Class("NSData"), "data")
	}
	d := Send(Class("NSData"), "dataWithBytes:length:", unsafe.Pointer(&b[0]), uint64(len(b)))
	runtime.KeepAlive(b)
	return d
}

// Bytes copies an NSData.
func Bytes(d ID) []byte {
	n := Get[uint64](d, "length")
	if n == 0 {
		return nil
	}
	p := Get[uintptr](d, "bytes")
	return append([]byte(nil), unsafe.Slice((*byte)(Ptr(p)), n)...)
}

// Array is an autoreleased NSArray of items.
func Array(items ...ID) ID {
	if len(items) == 0 {
		return Send(Class("NSArray"), "array")
	}
	a := Send(Class("NSArray"), "arrayWithObjects:count:", unsafe.Pointer(&items[0]), uint64(len(items)))
	runtime.KeepAlive(items)
	return a
}

// Items lists an NSArray (or NSSet via allObjects).
func Items(arr ID) []ID {
	n := Get[uint64](arr, "count")
	out := make([]ID, 0, n)
	for i := uint64(0); i < n; i++ {
		out = append(out, Send(arr, "objectAtIndex:", i))
	}
	return out
}

// URL is an autoreleased NSURL; nil when s isn't a valid URL.
func URL(s string) ID { return Send(Class("NSURL"), "URLWithString:", String(s)) }

// FileURL is an autoreleased file NSURL for path.
func FileURL(path string) ID { return Send(Class("NSURL"), "fileURLWithPath:", String(path)) }

// Image is an autoreleased NSImage decoded from PNG/ICNS bytes; [Size] sets its point size when non-zero.
func Image(b []byte, size Size) ID {
	img := Send(Send(Send(Class("NSImage"), "alloc"), "initWithData:", Data(b)), "autorelease")
	if img != 0 && size.W > 0 {
		Send(img, "setSize:", size)
	}
	return img
}

// ---- threads -------------------------------------------------------------------------------------------------

// IsMain is true on the main thread.
func IsMain() bool { return pthreadMainNP() != 0 }

var (
	queueMu sync.Mutex
	queue   []func()
)

// MainTrace, when set (timing traces only), is told how long each Async / After / Main callback ran on the main
// thread and which function queued it.
var MainTrace func(caller string, start time.Time, d time.Duration)

// traced wraps f to report to MainTrace under the name of the function skip frames up.
func traced(f func(), skip int) func() {
	name := "?"
	if pc, _, _, ok := runtime.Caller(skip); ok {
		if fn := runtime.FuncForPC(pc); fn != nil {
			name = fn.Name()
		}
	}
	return func() {
		t := time.Now()
		f()
		MainTrace(name, t, time.Since(t))
	}
}

// Async runs f on the main thread later (FIFO with other Async calls), inside an autorelease pool.
func Async(f func()) {
	if MainTrace != nil {
		f = traced(f, 2)
	}
	async(f)
}

func async(f func()) {
	queueMu.Lock()
	queue = append(queue, f)
	queueMu.Unlock()
	dispatchAsyncF(mainQueue, 0, mainTrampoline)
}

// After runs f on the main thread after ms milliseconds.
func After(ms int64, f func()) {
	if MainTrace != nil {
		f = traced(f, 2)
	}
	queueMu.Lock()
	afterSeq++
	id := afterSeq
	delayed[id] = f
	queueMu.Unlock()
	dispatchAfterF(dispatchTimeFn(0, ms*1_000_000), mainQueue, id, mainTrampoline)
}

var (
	delayed  = map[uintptr]func(){}
	afterSeq uintptr
	exact    = map[uintptr]uintptr{} // an AfterExact's id → its timer source
)

// AfterExact runs f on the main thread after d, on a timer with no leeway (DISPATCH_TIMER_STRICT): After's
// dispatch_after may fire up to about 10 % late, too late for a delay the user feels (the island's 100 ms rest).
func AfterExact(d time.Duration, f func()) {
	if MainTrace != nil {
		f = traced(f, 2)
	}
	const strict = 0x1 // DISPATCH_TIMER_STRICT
	src := sourceCreate(sourceTimerType, 0, strict, mainQueue)
	queueMu.Lock()
	afterSeq++
	id := afterSeq
	delayed[id], exact[id] = f, src
	queueMu.Unlock()
	objSetContext(src, id)
	sourceSetFn(src, exactTrampoline)
	sourceSetTimer(src, dispatchTimeFn(0, int64(d)), ^uint64(0), 0) // once (interval DISPATCH_TIME_FOREVER), no leeway
	objResume(src)
}

// runExact is the C entry point of an AfterExact timer (ctx: its id): it runs once, then the source goes.
func runExact(ctx uintptr) {
	queueMu.Lock()
	src := exact[ctx]
	delete(exact, ctx)
	queueMu.Unlock()
	if src != 0 {
		sourceCancel(src)
		objRelease(src)
	}
	runQueued(ctx)
}

// Main runs f on the main thread and waits for it (f runs at once when already there).
func Main(f func()) {
	if IsMain() {
		Pool(f)
		return
	}
	if MainTrace != nil {
		f = traced(f, 2)
	}
	done := make(chan struct{})
	async(func() { defer close(done); f() })
	<-done
}

// runQueued is the C entry point of Async (ctx 0: the oldest queued function) and After (ctx: its id).
func runQueued(ctx uintptr) {
	queueMu.Lock()
	var f func()
	if ctx != 0 {
		f = delayed[ctx]
		delete(delayed, ctx)
	} else if len(queue) > 0 {
		f, queue = queue[0], queue[1:]
	}
	queueMu.Unlock()
	if f != nil {
		Pool(func() { defer Recover("main"); f() })
	}
}

// Pool runs f inside an autorelease pool (for Cocoa calls off the main run loop). A pool belongs to the thread
// that pushed it, so the goroutine stays on that thread until the pop: otherwise Go may move it in between and
// the pop lands on another thread's pool stack (a crash). The lock nests, so the main thread stays locked.
func Pool(f func()) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	p := poolPush()
	defer poolPop(p)
	f()
}

// Recover logs a panic in Go code called from Objective-C (a panic there would abort the process). Use: defer Recover("what").
func Recover(where string) {
	if r := recover(); r != nil {
		log.Printf("cocoa: panic in %s: %v\n%s", where, r, debug.Stack())
	}
}

// ---- classes and blocks --------------------------------------------------------------------------------------

// Method is one method of a class made by [Define]: Fn is func(self ID, cmd objc.SEL, args...) with
// uintptr-sized arguments (ID, int, bool, uintptr…) and at most one such result.
type Method struct {
	Sel string
	Fn  any
}

var (
	classMu sync.Mutex
	classes = map[string]objc.Class{}
)

// Define makes (once per process) an Objective-C class name: super + protocols + methods. Later calls return the
// existing class. Panics when the runtime refuses it (a programming error).
func Define(name, super string, protocols []string, methods ...Method) ID {
	classMu.Lock()
	defer classMu.Unlock()
	if c, ok := classes[name]; ok {
		return ID(c)
	}
	var protos []*objc.Protocol
	for _, p := range protocols {
		if pr := objc.GetProtocol(p); pr != nil {
			protos = append(protos, pr)
		}
	}
	defs := make([]objc.MethodDef, 0, len(methods))
	for _, m := range methods {
		defs = append(defs, objc.MethodDef{Cmd: Sel(m.Sel), Fn: m.Fn})
	}
	c, err := objc.RegisterClass(name, objc.GetClass(super), protos, nil, defs)
	if err != nil {
		panic(fmt.Errorf("cocoa: class %s: %w", name, err))
	}
	classes[name] = c
	return ID(c)
}

// Block wraps fn (func(objc.Block, args...)) as an Objective-C block for completion handlers. The block lives until
// released: callers that hand it to an API which copies it may Release it after the call.
func Block(fn any) objc.Block { return objc.NewBlock(fn) }

// Ivar maps Objective-C objects (delegates, targets) to Go state, keyed by self.
type Ivar[T any] struct {
	mu sync.Mutex
	m  map[ID]T
}

// Set associates v with obj.
func (t *Ivar[T]) Set(obj ID, v T) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.m == nil {
		t.m = map[ID]T{}
	}
	t.m[obj] = v
}

// Get is obj's value (zero when none).
func (t *Ivar[T]) Get(obj ID) T {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.m[obj]
}

// Delete forgets obj.
func (t *Ivar[T]) Delete(obj ID) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.m, obj)
}

// CallBlock invokes an Objective-C block received from AppKit/WebKit (a completion or decision handler) with
// pointer-sized args. Blocks made in Go ([Block]) are called directly instead.
func CallBlock(b ID, args ...uintptr) {
	if b == 0 {
		return
	}
	invoke := *(*uintptr)(Ptr(uintptr(b) + 16)) // struct Block_layout: isa, flags, reserved, invoke
	purego.SyscallN(invoke, append([]uintptr{uintptr(b)}, args...)...)
}

// RGB is an autoreleased sRGB NSColor from 8-bit components.
func RGB(r, g, b uint8) ID {
	return Send(Class("NSColor"), "colorWithSRGBRed:green:blue:alpha:", float64(r)/255, float64(g)/255, float64(b)/255, float64(1))
}

// Dark reports whether appearance (an NSAppearance; nil = the app's) is a dark one.
func Dark(appearance ID) bool {
	if appearance == 0 {
		appearance = Send(App(), "effectiveAppearance")
	}
	appearanceOnce.Do(func() {
		appearanceNames = Retain(Array(StringConst("AppKit", "NSAppearanceNameAqua"), StringConst("AppKit", "NSAppearanceNameDarkAqua")))
	})
	return GoString(Send(appearance, "bestMatchFromAppearancesWithNames:", appearanceNames)) == "NSAppearanceNameDarkAqua"
}

var (
	appearanceOnce  sync.Once
	appearanceNames ID
)

// Dynamic is an NSColor that is light in light mode and dark in dark mode (resolved by AppKit on every draw).
func Dynamic(light, dark [3]uint8) ID {
	blk := Block(func(_ objc.Block, appearance ID) ID {
		c := light
		if Dark(appearance) {
			c = dark
		}
		return RGB(c[0], c[1], c[2])
	})
	return Send(Class("NSColor"), "colorWithName:dynamicProvider:", ID(0), blk)
}
