package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"slices"
	"strconv"
	"time"
)

type voiceRow struct {
	RGB      [108]uint8 `json:"rgb"`
	Name     [64]uint8  `json:"name"`
	Width    int        `json:"width"`
	Speaking bool       `json:"speaking"`
	Level    int        `json:"level"`
}

type voiceFrame struct {
	Epoch      uint64     `json:"epoch"`
	Rows       []voiceRow `json:"rows"`
	Pick       *voiceRow  `json:"pick,omitempty"`
	PickSerial uint64     `json:"pick_serial"`
}

func voiceSignature(f callFrame, row participant) voiceRow {
	name, width := rosterNameKey(f, row)
	sample := voiceRow{Name: name, Width: width, Speaking: !row.idle, Level: row.haloLevel}
	for y := range 6 {
		for x := range 6 {
			r, g, b := 0, 0, 0
			for rangeY := range 3 {
				for rangeX := range 3 {
					// The same centered 60% of the portrait as the API
					// image. Skip the circular border and voice animation.
					u := 0.2 + (float64(x)+(float64(rangeX)+0.5)/3)*0.1
					v := 0.2 + (float64(y)+(float64(rangeY)+0.5)/3)*0.1
					c := f.sample(row.avatar, u, v)
					r, g, b = r+int(c.R), g+int(c.G), b+int(c.B)
				}
			}
			i := (y*6 + x) * 3
			sample.RGB[i], sample.RGB[i+1], sample.RGB[i+2] = uint8(r/9), uint8(g/9), uint8(b/9)
		}
	}
	return sample
}

type voiceBridge struct {
	port, token string
	cancel      context.CancelFunc
	queue       chan voiceFrame
	ready       chan struct{}
	latest      voiceFrame // mutated only by the Windows UI thread
}

func startVoiceBridge(requestSelect func()) (*voiceBridge, error) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	var secret [24]byte
	if _, err := rand.Read(secret[:]); err != nil {
		listener.Close()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	b := &voiceBridge{port: port, token: hex.EncodeToString(secret[:]), cancel: cancel, queue: make(chan voiceFrame, 1), ready: make(chan struct{})}
	go b.serve(ctx, listener, requestSelect)
	return b, nil
}

func (b *voiceBridge) serve(ctx context.Context, listener net.Listener, requestSelect func()) {
	defer listener.Close()
	unblock := context.AfterFunc(ctx, func() { listener.Close() })
	defer unblock()
	for ctx.Err() == nil {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		b.send(ctx, conn, requestSelect)
	}
}

func (b *voiceBridge) send(ctx context.Context, conn net.Conn, requestSelect func()) {
	defer conn.Close()
	unblock := context.AfterFunc(ctx, func() { conn.Close() })
	defer unblock()
	conn.SetReadDeadline(time.Now().Add(4 * time.Second))
	reader := bufio.NewReaderSize(conn, 128)
	line, err := reader.ReadSlice('\n')
	if err != nil || subtle.ConstantTimeCompare(line, []byte(b.token+"\n")) != 1 {
		return
	}
	conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(conn, "READY\n"); err != nil {
		return
	}
	select {
	case <-b.ready:
	default:
		close(b.ready)
	}
	conn.SetReadDeadline(time.Time{})
	disconnected := make(chan struct{})
	go func() {
		defer close(disconnected)
		for {
			line, err := reader.ReadSlice('\n')
			if err != nil {
				return
			}
			if requestSelect != nil && string(line) == "SELECT\n" {
				requestSelect()
			}
		}
	}()
	encoder := json.NewEncoder(conn)
	for {
		select {
		case <-ctx.Done():
			return
		case <-disconnected:
			return
		case frame := <-b.queue:
			conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
			if encoder.Encode(frame) != nil {
				return
			}
		}
	}
}

func (b *voiceBridge) observe(epoch uint64, rows []voiceRow) {
	if b.latest.Epoch == epoch && slices.Equal(b.latest.Rows, rows) {
		return
	}
	if b.latest.Epoch != epoch {
		b.latest = voiceFrame{Epoch: epoch}
	}
	b.latest.Rows = rows
	b.enqueue()
}

func (b *voiceBridge) pick(row voiceRow) {
	b.latest.Pick = &row
	b.latest.PickSerial++
	b.enqueue()
}

func (b *voiceBridge) enqueue() {
	// Keep the newest state; a slow receiver must never stall frame capture.
	select {
	case <-b.queue:
	default:
	}
	b.queue <- b.latest
}
