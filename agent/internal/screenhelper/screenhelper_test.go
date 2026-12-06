// SPDX-License-Identifier: GPL-3.0-or-later

package screenhelper

import (
	"errors"
	"image"
	"net"
	"reflect"
	"sync"
	"testing"

	"orbit/internal/platform"
)

type fakeBackend struct {
	mu     sync.Mutex
	img    *image.RGBA
	inputs [][]platform.InputEvent
	err    error
	hidden bool
}

func (b *fakeBackend) Monitors() ([]platform.Monitor, error) {
	return []platform.Monitor{{Width: 40, Height: 40, Primary: true}}, nil
}
func (b *fakeBackend) Open(m platform.Monitor, scale float64) (platform.Grabber, error) {
	if m.Width == 0 {
		return nil, errors.New("no such monitor")
	}
	return &fakeGrab{b: b}, nil
}
func (b *fakeBackend) Input(m platform.Monitor, evs []platform.InputEvent) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.inputs = append(b.inputs, evs)
	return b.err
}

type fakeGrab struct{ b *fakeBackend }

func (g *fakeGrab) Grab() (*image.RGBA, error) { return g.b.img, nil }
func (g *fakeGrab) Close()                     {}
func (g *fakeGrab) HideCursor(h bool)          { g.b.hidden = h }

func dial(t *testing.T, b Backend) *Client {
	t.Helper()
	c, h := net.Pipe()
	go func() { Serve(h, b); h.Close() }()
	cl, err := NewClient(c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cl.Close() })
	return cl
}

func TestFrames(t *testing.T) {
	b := &fakeBackend{img: image.NewRGBA(image.Rect(0, 0, 40, 40))}
	for i := range b.img.Pix {
		b.img.Pix[i] = byte(i)
	}
	c := dial(t, b)
	if err := c.Open(platform.Monitor{}, 1); err == nil {
		t.Fatal("opened no monitor")
	}
	if err := c.Open(platform.Monitor{Width: 40, Height: 40}, 1); err != nil {
		t.Fatal(err)
	}
	if err := c.HideCursor(true); err != nil || !b.hidden {
		t.Fatalf("cursor: %v %v", err, b.hidden)
	}
	img, err := c.Grab()
	if err != nil || !reflect.DeepEqual(img.Pix, b.img.Pix) {
		t.Fatalf("first frame differs (%v)", err)
	}
	// a change in one stripe travels alone and lands in place
	b.img.Pix[40*4*20+7] = 0xEE
	var enc frameEncoder
	full := enc.encode(b.img.Pix, b.img.Stride, 40, 40, false)
	b.img.Pix[40*4*35] = 0x11
	part := enc.encode(b.img.Pix, b.img.Stride, 40, 40, false)
	if len(part) >= len(full)/2 {
		t.Fatalf("unchanged stripes were sent: %d of %d bytes", len(part), len(full))
	}
	img, err = c.Grab()
	if err != nil || !reflect.DeepEqual(img.Pix, b.img.Pix) {
		t.Fatalf("second frame differs (%v)", err)
	}
	f, err := c.GrabRaw()
	if err != nil || f.W != 40 || f.H != 40 || f.BGRA {
		t.Fatalf("raw: %+v %v", f.W, err)
	}
}

func TestInputAndMonitors(t *testing.T) {
	b := &fakeBackend{}
	c := dial(t, b)
	evs := []platform.InputEvent{{Kind: "click", Button: "left", Count: 1}, {Kind: "key", Keys: []platform.Key{{VK: 0x5B, Ext: true}}}}
	if err := c.Input(platform.Monitor{Width: 10}, evs); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(b.inputs, [][]platform.InputEvent{evs}) {
		t.Fatalf("inputs %+v", b.inputs)
	}
	b.err = platform.ErrInputBlocked
	if err := c.Input(platform.Monitor{}, evs); !errors.Is(err, platform.ErrInputBlocked) {
		t.Fatalf("blocked: %v", err)
	}
	b.err = errors.New("boom")
	if err := c.Input(platform.Monitor{}, evs); err == nil || errors.Is(err, ErrGone) {
		t.Fatalf("error: %v", err)
	}
	mons, err := c.Monitors()
	if err != nil || len(mons) != 1 || !mons[0].Primary {
		t.Fatalf("monitors %+v %v", mons, err)
	}
	if c.Broken() {
		t.Fatal("broken after errors from the backend")
	}
}

func TestGone(t *testing.T) {
	c, h := net.Pipe()
	go func() { Serve(h, &fakeBackend{}); h.Close() }()
	cl, err := NewClient(c)
	if err != nil {
		t.Fatal(err)
	}
	h.Close()
	if err := cl.Input(platform.Monitor{}, nil); !errors.Is(err, ErrGone) || !cl.Broken() {
		t.Fatalf("after the helper went: %v", err)
	}
}

func TestVersionMismatch(t *testing.T) {
	c, h := net.Pipe()
	done := make(chan error, 1)
	go func() { done <- Serve(h, &fakeBackend{}); h.Close() }()
	go writeJSON(c, opHello, hello{V: Version + 1})
	if st, _, err := readMsg(c, maxAnswer, nil); err != nil || st != stErr {
		t.Fatalf("answer %d %v", st, err)
	}
	if err := <-done; !errors.Is(err, ErrProtocol) {
		t.Fatalf("serve: %v", err)
	}
	c.Close()
}
