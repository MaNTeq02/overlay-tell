package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"image"
	"net"
	"testing"
	"time"
)

func TestHybridVoiceBridgeKeepsLatestFrameAndAuthenticates(t *testing.T) {
	bridge, err := startVoiceBridge()
	if err != nil {
		t.Fatal(err)
	}
	defer bridge.cancel()
	open := func() net.Conn {
		t.Helper()
		conn, err := net.DialTimeout("tcp4", "127.0.0.1:"+bridge.port, 2*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { conn.Close() })
		conn.SetDeadline(time.Now().Add(2 * time.Second))
		return conn
	}
	// An unrelated local client cannot see participant signals.
	unauthorized := open()
	fmt.Fprintln(unauthorized, "wrong-token")
	var probe [1]byte
	if n, err := unauthorized.Read(probe[:]); n != 0 || err == nil {
		t.Fatal("unauthenticated client received a frame")
	}
	f := callFixture(1, 1, false)
	var d voiceDetector
	rows := d.members(f, image.Pt(82, 83), 96, time.Now())
	v := voiceSignature(f, rows[0])
	if !v.Speaking || v.Width <= 0 {
		t.Fatal("the frame did not carry a voice cue")
	}
	bridge.observe(1, []voiceRow{{Speaking: false}})
	bridge.observe(2, []voiceRow{v})
	bridge.pick(v)
	conn := open()
	fmt.Fprintln(conn, bridge.token)
	reader := bufio.NewReader(conn)
	line, err := reader.ReadString('\n')
	if err != nil || line != "READY\n" {
		t.Fatalf("handshake %q (%v)", line, err)
	}
	select {
	case <-bridge.ready:
	case <-time.After(time.Second):
		t.Fatal("readiness was not reported")
	}
	decode := json.NewDecoder(reader)
	var frame voiceFrame
	if err := decode.Decode(&frame); err != nil {
		t.Fatal(err)
	}
	if frame.Epoch != 2 || len(frame.Rows) != 1 || frame.Rows[0] != v || frame.Pick == nil || *frame.Pick != v {
		t.Fatalf("unexpected frame: %+v", frame)
	}
	bridge.observe(3, nil)
	frame = voiceFrame{}
	if err := decode.Decode(&frame); err != nil || frame.Epoch != 3 || len(frame.Rows) != 0 || frame.Pick != nil {
		t.Fatalf("stale cue survived a call change: %+v (%v)", frame, err)
	}
}
